package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gunzipTestBody(t *testing.T, data []byte) string {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	body, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestAcceptsGzip(t *testing.T) {
	for _, tc := range []struct {
		header string
		want   bool
	}{
		{"", false}, {"br, gzip", true}, {"gzip;q=0, *;q=1", false},
		{"br, *;q=0.5", true}, {"gzip;q=0.3", true}, {"gzip;q=bad", false},
	} {
		if got := acceptsGzip(tc.header); got != tc.want {
			t.Errorf("%q: got %v, want %v", tc.header, got, tc.want)
		}
	}
}

func TestCompressAPI(t *testing.T) {
	handler := compressAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"name": "Casa"})
	}))
	for _, encoding := range []string{"gzip", "gzip;q=0", ""} {
		r := httptest.NewRequest(http.MethodGet, "/api/imoveis", nil)
		r.Header.Set("Accept-Encoding", encoding)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		body := w.Body.String()
		if encoding == "gzip" {
			if w.Header().Get("Content-Encoding") != "gzip" {
				t.Fatal("missing gzip encoding")
			}
			body = gunzipTestBody(t, w.Body.Bytes())
		} else if w.Header().Get("Content-Encoding") != "" {
			t.Fatal("unexpected encoding")
		}
		if !strings.Contains(body, `"name":"Casa"`) || !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("unexpected response: %s, %v", body, w.Header())
		}
	}
}

func TestStaticPrecompressedAsset(t *testing.T) {
	dir := t.TempDir()
	asset := filepath.Join(dir, "assets", "js", "bundle.js")
	if err := os.MkdirAll(filepath.Dir(asset), 0755); err != nil {
		t.Fatal(err)
	}
	const source = "const value = 42;"
	if err := os.WriteFile(asset, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	_, _ = writer.Write([]byte(source))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(asset+".gz", compressed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	handler := staticHandler(dir)
	for _, encoding := range []string{"gzip", "gzip;q=0"} {
		r := httptest.NewRequest(http.MethodGet, "/assets/js/bundle.js?v=1", nil)
		r.Header.Set("Accept-Encoding", encoding)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		body := w.Body.String()
		if encoding == "gzip" {
			if w.Header().Get("Content-Encoding") != "gzip" {
				t.Fatal("missing gzip encoding")
			}
			body = gunzipTestBody(t, w.Body.Bytes())
		}
		if body != source || !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("unexpected response: %s, %v", body, w.Header())
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/assets/js/bundle.js", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("Range", "bytes=0-3")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || w.Header().Get("Content-Encoding") != "" || w.Body.String() != source[:4] {
		t.Fatalf("unexpected range response: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
}
