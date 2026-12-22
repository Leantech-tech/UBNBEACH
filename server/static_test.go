package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStaticServeSiteForCompanyNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("site"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := staticHandler(dir)
	for _, path := range []string{"/Pousada%20S%C3%A3o%20Jos%C3%A9", "/Pousada.S%C3%A3o", "/Casa%2FMar"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || w.Body.String() != "site" {
			t.Errorf("%s: %d %q", path, w.Code, w.Body.String())
		}
	}
	for _, path := range []string{"/.env", "/server/config.go"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: esperado 404, recebido %d", path, w.Code)
		}
	}
}
