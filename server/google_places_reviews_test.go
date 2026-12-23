package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const testPlacesProperty = "7fd6a3c1-9e11-4fa0-9e73-c062877fe6e5"
const testPlacesID = "ChIJ38AqwcdRzZQRtFOuxO-mY84"

func TestDefaultGooglePlacesProfile(t *testing.T) {
	profiles, err := parseGooglePlacesProfiles(defaultGooglePlacesProfiles)
	if err != nil || profiles[testPlacesProperty].PlaceID != testPlacesID {
		t.Fatalf("perfil padrão inválido: %v", err)
	}
	for _, raw := range []string{
		`{"invalid":{"placeId":"abc"}}`,
		`{"7fd6a3c1-9e11-4fa0-9e73-c062877fe6e5":{"placeId":"../other"}}`,
		`null`,
	} {
		if _, err := parseGooglePlacesProfiles([]byte(raw)); err == nil {
			t.Fatalf("configuração inválida aceita: %s", raw)
		}
	}
}

func TestGooglePlacesDetails(t *testing.T) {
	var calls atomic.Int32
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/v1/places/"+testPlacesID ||
			r.Header.Get("X-Goog-Api-Key") != "test-key" || r.URL.RawQuery != "" ||
			!strings.Contains(r.Header.Get("X-Goog-FieldMask"), "reviews") {
			t.Error("solicitação Places incorreta")
		}
		fmt.Fprintf(w, `{"id":%q,"displayName":{"text":"Recanto Uba"},"rating":4.8,"userRatingCount":45,
			"googleMapsUri":"https://maps.google.com/?cid=1","attributions":[{"provider":"Fonte","providerUri":"https://example.org/"}],
			"reviews":[
			{"name":"a","rating":5,"originalText":{"text":"Ótimo"},"text":{"text":"Great"},"publishTime":"2026-01-01T10:00:00Z","googleMapsUri":"https://maps.google.com/review/1","authorAttribution":{"displayName":"Ana","uri":"https://www.google.com/maps/contrib/1","photoUri":"https://lh3.googleusercontent.com/a/1"}},
			{"name":"b","rating":4,"authorAttribution":{"uri":"javascript:bad()","photoUri":"https://evil.example/a"}},
			{"name":"c","rating":3},{"name":"d","rating":2},{"name":"e","rating":1},{"name":"f","rating":5}]
		}`, testPlacesID)
	}))
	defer google.Close()
	client := &googlePlacesClient{key: "test-key", httpClient: google.Client(), baseURL: google.URL + "/v1/places/"}
	result, err := client.placeDetails(context.Background(), googlePlacesProfile{PlaceID: testPlacesID, Name: "Recanto Uba"})
	if err != nil || !result.Available || result.Media != 4.8 || result.Total != 45 || len(result.Avaliacoes) != 5 || calls.Load() != 1 {
		t.Fatalf("resultado inválido: %+v, %v", result, err)
	}
	first, second := result.Avaliacoes[0], result.Avaliacoes[1]
	if first.Comentario != "Ótimo" || first.AuthorURL == "" || first.AuthorPhotoURL == "" || first.SourceURL == "" ||
		second.AuthorURL != "" || second.AuthorPhotoURL != "" || len(result.Attributions) != 1 {
		t.Fatalf("atribuições inválidas: %+v, %+v", first, second)
	}
}

func TestGooglePlacesHandlerAndQuota(t *testing.T) {
	var calls atomic.Int32
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprintf(w, `{"id":%q,"rating":5,"userRatingCount":1,"reviews":[{"name":"a","rating":5,"text":{"text":"Bom"}}]}`, testPlacesID)
	}))
	defer google.Close()
	limitReached := false
	app := empresaTestApp(t, func(query string, args []driver.NamedValue) ([][]driver.Value, error) {
		switch {
		case strings.Contains(query, "FROM imoveis"):
			if len(args) != 1 || args[0].Value != testPlacesProperty {
				t.Fatal("imóvel incorreto")
			}
			return [][]driver.Value{{"Recanto Uba"}}, nil
		case strings.Contains(query, "INSERT INTO google_places_usage"):
			if len(args) != 1 || args[0].Value != int64(800) {
				t.Fatalf("limite incorreto: %v", args)
			}
			if limitReached {
				return nil, nil
			}
			return [][]driver.Value{{int64(1)}}, nil
		default:
			t.Fatalf("consulta inesperada: %s", query)
			return nil, nil
		}
	})
	app.googlePlaces = &googlePlacesClient{
		key: "test-key", monthlyLimit: 800,
		profiles:   map[string]googlePlacesProfile{testPlacesProperty: {PlaceID: testPlacesID, Name: "Recanto Uba"}},
		httpClient: google.Client(), baseURL: google.URL + "/v1/places/",
	}
	request := func(id string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		app.listGoogleAvaliacoes(rec, req)
		return rec
	}
	rec := request(testPlacesProperty)
	var result googlePlacesResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil ||
		!result.Available || result.Source != "places" || result.Total != 1 || calls.Load() != 1 ||
		rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "test-key") {
		t.Fatalf("resposta inválida: %d %s", rec.Code, rec.Body.String())
	}
	limitReached = true
	rec = request(testPlacesProperty)
	if rec.Code != http.StatusTooManyRequests || calls.Load() != 1 || !strings.Contains(rec.Body.String(), `"limited":true`) {
		t.Fatalf("limite não respeitado: %d %s", rec.Code, rec.Body.String())
	}
	app.googlePlaces.key = ""
	rec = request(testPlacesProperty)
	if rec.Code != http.StatusOK || calls.Load() != 1 || !strings.Contains(rec.Body.String(), "query_place_id=") ||
		strings.Contains(rec.Body.String(), `"available":true`) {
		t.Fatalf("fallback sem chave inválido: %d %s", rec.Code, rec.Body.String())
	}
	rec = request("11111111-1111-1111-1111-111111111111")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), testPlacesID) {
		t.Fatalf("vínculo de outro imóvel exposto: %d %s", rec.Code, rec.Body.String())
	}
}
