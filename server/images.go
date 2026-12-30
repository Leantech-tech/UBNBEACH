package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/gif"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/heic"
	"github.com/gen2brain/webp"
)

const (
	imageProxyVersion    = "3"
	imageProxyMaxBytes   = 32 << 20
	imageProxyMinWidth   = 32
	imageProxyMaxWidth   = 2400
	imageProxyDefaultW   = 960
	imageProxyDefaultQ   = 74
	imageProxyCacheTTL   = 24 * time.Hour
	imageProxyMaxWorkers = 4
	storageProxyBase     = "https://apilocacao.leantechautomacao.com.br/api/v1/storage/object?url="
	imageSourceHost      = "s3.leantechautomacao.com.br"
)

// imageProxy busca a foto original no storage, redimensiona e converte para
// WebP, guardando o resultado em cache em disco. As fotos dos imóveis são
// publicadas em tamanho original (às vezes com vários MB e até HEIC), o que
// tornava o catálogo lento; aqui cada tamanho é gerado uma única vez.
type imageProxy struct {
	client   *http.Client
	cacheDir string
	sem      chan struct{}
	mu       sync.Mutex
	inflight map[string]chan struct{}
}

func newImageProxy(cacheDir string) *imageProxy {
	if cacheDir == "" {
		cacheDir = strings.TrimSpace(os.Getenv("IMG_CACHE_DIR"))
	}
	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "ubnbeach-image-cache")
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		log.Printf("AVISO: não foi possível criar cache de imagens em %s: %v", cacheDir, err)
		cacheDir = ""
	}
	go pruneImageCache(cacheDir)
	go warmImageProxy()
	return &imageProxy{
		client: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				MaxIdleConns:        32,
				MaxIdleConnsPerHost: 16,
				IdleConnTimeout:     90 * time.Second,
			},
		},
		cacheDir: cacheDir,
		sem:      make(chan struct{}, imageProxyMaxWorkers),
		inflight: make(map[string]chan struct{}),
	}
}

func pruneImageCache(dir string) {
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-imageProxyCacheTTL * 14)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// warmImageProxy inicializa o codec WebP (WASM) em segundo plano para que o
// primeiro visitante não pague o custo de compilação do módulo.
func warmImageProxy() {
	var buf bytes.Buffer
	sample := image.NewRGBA(image.Rect(0, 0, 4, 4))
	_ = webp.Encode(&buf, sample, webp.Options{Quality: imageProxyDefaultQ, Method: 2})
}

func init() {
	heic.ForceWasmMode = true
}

func validImageSource(raw string) bool {
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return parsed.Scheme == "https" &&
		parsed.Hostname() == imageSourceHost &&
		parsed.Port() == "" &&
		parsed.User == nil &&
		strings.HasPrefix(parsed.Path, "/locacao/imoveis/")
}

func clampInt(value, min, max, fallback int) int {
	if value == 0 {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func (p *imageProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	source := r.URL.Query().Get("url")
	if !validImageSource(source) {
		http.Error(w, "imagem inválida", http.StatusBadRequest)
		return
	}
	width, _ := strconv.Atoi(r.URL.Query().Get("w"))
	width = clampInt(width, imageProxyMinWidth, imageProxyMaxWidth, imageProxyDefaultW)
	quality, _ := strconv.Atoi(r.URL.Query().Get("q"))
	quality = clampInt(quality, 40, 90, imageProxyDefaultQ)

	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%d", imageProxyVersion, source, width, quality)))
	key := hex.EncodeToString(sum[:])
	cachePath := ""
	if p.cacheDir != "" {
		cachePath = filepath.Join(p.cacheDir, key+".img")
		if data, err := os.ReadFile(cachePath); err == nil {
			serveCachedImage(w, r, data, key)
			return
		}
	}

	data, err := p.getOrRender(r.Context(), key, cachePath, source, width, quality)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("imagem: falha ao preparar %s (%dpx): %v", source, width, err)
		}
		http.Error(w, "não foi possível carregar a imagem", http.StatusBadGateway)
		return
	}
	serveCachedImage(w, r, data, key)
}

func (p *imageProxy) getOrRender(ctx context.Context, key, cachePath, source string, width, quality int) ([]byte, error) {
	p.mu.Lock()
	if wait, busy := p.inflight[key]; busy {
		p.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if cachePath != "" {
			if data, err := os.ReadFile(cachePath); err == nil {
				return data, nil
			}
		}
		return nil, errors.New("imagem não pôde ser gerada")
	}
	wait := make(chan struct{})
	p.inflight[key] = wait
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.inflight, key)
		close(wait)
		p.mu.Unlock()
	}()

	select {
	case p.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-p.sem }()

	data, err := p.render(ctx, source, width, quality)
	if err != nil {
		return nil, err
	}
	if cachePath != "" {
		tmp := fmt.Sprintf("%s.%d.tmp", cachePath, os.Getpid())
		if err := os.WriteFile(tmp, data, 0o644); err == nil {
			if err := os.Rename(tmp, cachePath); err != nil {
				_ = os.Remove(tmp)
			}
		}
	}
	return data, nil
}

func (p *imageProxy) render(ctx context.Context, source string, width, quality int) ([]byte, error) {
	original, err := p.fetchOriginal(ctx, source)
	if err != nil {
		return nil, err
	}
	img, err := decodeImageBytes(original)
	if err != nil {
		return nil, err
	}
	if bounds := img.Bounds(); bounds.Dx() > width {
		img = imaging.Resize(img, width, 0, imaging.CatmullRom)
	}
	var out bytes.Buffer
	if err := webp.Encode(&out, img, webp.Options{Quality: quality, Method: 2}); err != nil {
		out.Reset()
		if jpegErr := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); jpegErr != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

func (p *imageProxy) fetchOriginal(ctx context.Context, source string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, storageProxyBase+url.QueryEscape(source), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/*,*/*;q=0.8")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("storage respondeu %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, imageProxyMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > imageProxyMaxBytes {
		return nil, errors.New("imagem original muito grande")
	}
	return data, nil
}

func decodeImageBytes(raw []byte) (image.Image, error) {
	if len(raw) > 12 {
		header := raw[:12]
		if string(header[0:4]) == "RIFF" && string(header[8:12]) == "WEBP" {
			if img, err := webp.Decode(bytes.NewReader(raw), webp.Options{AutoRotate: true}); err == nil {
				return img, nil
			}
		}
		if string(header[4:8]) == "ftyp" {
			if img, err := heic.Decode(bytes.NewReader(raw)); err == nil {
				return img, nil
			}
		}
	}
	if img, err := imaging.Decode(bytes.NewReader(raw), imaging.AutoOrientation(true)); err == nil {
		return img, nil
	}
	if img, err := heic.Decode(bytes.NewReader(raw)); err == nil {
		return img, nil
	}
	if img, err := webp.Decode(bytes.NewReader(raw), webp.Options{AutoRotate: true}); err == nil {
		return img, nil
	}
	return nil, errors.New("formato de imagem não suportado")
}

func serveCachedImage(w http.ResponseWriter, r *http.Request, data []byte, key string) {
	contentType := "image/webp"
	if len(data) > 2 && data[0] == 0xFF && data[1] == 0xD8 {
		contentType = "image/jpeg"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", `"`+key+`"`)
	if r.Header.Get("If-None-Match") == `"`+key+`"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
