package main

import (
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// staticHandler serve os arquivos do site, bloqueando acesso a
// credenciais, código do servidor e dependências. Links de empresas e
// imóveis recebem o index.html para que o frontend resolva a rota.
func staticHandler(siteDir string) http.Handler {
	fileServer := http.FileServer(http.Dir(siteDir))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + r.URL.Path)

		if isBlockedPath(clean) {
			http.NotFound(w, r)
			return
		}

		if strings.HasPrefix(clean, "/assets/") {
			if r.URL.Query().Has("v") {
				w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=86400")
			}
		}

		if strings.HasPrefix(clean, "/assets/") && (strings.HasSuffix(clean, ".js") || strings.HasSuffix(clean, ".css")) {
			w.Header().Add("Vary", "Accept-Encoding")
			if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Get("Accept-Encoding")) {
				compressedPath := filepath.Join(siteDir, filepath.FromSlash(strings.TrimPrefix(clean, "/"))+".gz")
				if file, err := os.Open(compressedPath); err == nil {
					defer file.Close()
					if info, statErr := file.Stat(); statErr == nil {
						if contentType := mime.TypeByExtension(path.Ext(clean)); contentType != "" {
							w.Header().Set("Content-Type", contentType)
						}
						w.Header().Set("Content-Encoding", "gzip")
						http.ServeContent(w, r, path.Base(clean)+".gz", info.ModTime(), file)
						return
					}
				}
			}
		}

		last := path.Base(clean)
		escaped := strings.Trim(r.URL.EscapedPath(), "/")
		singleSegment := escaped != "" && !strings.Contains(escaped, "/")
		if !strings.Contains(last, ".") || singleSegment {
			// Sem extensão: se não existe arquivo físico (ou é um
			// diretório sem index.html), serve o SPA
			rewrite := true
			if f, err := http.Dir(siteDir).Open(strings.TrimPrefix(clean, "/")); err == nil {
				if info, statErr := f.Stat(); statErr == nil && !info.IsDir() {
					rewrite = false
				}
				f.Close()
			}
			if rewrite {
				r.URL.Path = "/"
				r.URL.RawPath = ""
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}

func isBlockedPath(p string) bool {
	if p == "/" {
		return false
	}
	// Bloqueia qualquer segmento oculto (/.env, /.git, ...)
	for _, segment := range strings.Split(p, "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	// Bloqueia diretórios internos do projeto
	for _, prefix := range []string{"/server/", "/node_modules/", "/scripts/"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
