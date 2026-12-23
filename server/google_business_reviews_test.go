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

func TestGoogleReviewsOAuthPaginationAndCache(t *testing.T) {
	var tokens, requests atomic.Int32
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			if r.Method != http.MethodPost || r.ParseForm() != nil ||
				r.Form.Get("refresh_token") != "refresh" || r.Form.Get("grant_type") != "refresh_token" {
				t.Error("solicitação OAuth incorreta")
			}
			n := tokens.Add(1)
			fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600}`, n)
		case r.URL.Path == "/v4/accounts/123/locations/456/reviews":
			n := requests.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Authorization") != "Bearer token-2" || r.URL.Query().Get("pageSize") != "50" {
				t.Error("autorização ou paginação incorreta")
			}
			if r.URL.Query().Get("pageToken") == "next & page" {
				fmt.Fprint(w, `{"averageRating":4.5,"totalReviewCount":2,"reviews":[{"reviewId":"b","starRating":"FOUR","reviewer":{"isAnonymous":true},"createTime":"2026-01-01T10:00:00Z"}]}`)
				return
			}
			fmt.Fprint(w, `{"averageRating":4.5,"totalReviewCount":2,"nextPageToken":"next & page","reviews":[{"reviewId":"a","starRating":"FIVE","reviewer":{"displayName":"Ana"},"comment":"Ótimo","createTime":"2026-02-01T10:00:00Z"}]}`)
		default:
			t.Errorf("caminho inesperado %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer google.Close()
	client := &googleBusinessClient{
		clientID: "client", clientSecret: "secret", refreshToken: "refresh",
		httpClient: google.Client(), tokenURL: google.URL + "/token", reviewsBase: google.URL + "/v4",
	}
	profile := googleBusinessProfile{AccountID: "123", LocationID: "456"}
	page, err := client.reviews(context.Background(), profile, "")
	if err != nil || page.Media != 4.5 || page.Total != 2 || len(page.Avaliacoes) != 1 ||
		page.Avaliacoes[0].Nota != 5 || page.Avaliacoes[0].Nome != "Ana" {
		t.Fatalf("primeira página inválida: %+v, %v", page, err)
	}
	if _, err := client.reviews(context.Background(), profile, ""); err != nil {
		t.Fatal(err)
	}
	if tokens.Load() != 2 || requests.Load() != 2 {
		t.Fatalf("cache ou renovação incorretos: tokens=%d consultas=%d", tokens.Load(), requests.Load())
	}
	page, err = client.reviews(context.Background(), profile, "next & page")
	if err != nil || len(page.Avaliacoes) != 1 || page.Avaliacoes[0].Nome != "Usuário do Google" ||
		page.Avaliacoes[0].Nota != 4 {
		t.Fatalf("segunda página inválida: %+v, %v", page, err)
	}
}

func TestGoogleReviewsCompanyIsolation(t *testing.T) {
	const property = "22222222-2222-2222-2222-222222222222"
	const company = "11111111-1111-1111-1111-111111111111"
	app := empresaTestApp(t, func(query string, args []driver.NamedValue) ([][]driver.Value, error) {
		if !strings.Contains(query, "JOIN empresas") || len(args) != 1 || args[0].Value != property {
			t.Fatalf("consulta inesperada: %s, %v", query, args)
		}
		return [][]driver.Value{{company, "Empresa A"}}, nil
	})
	app.googleReviews = &googleBusinessClient{profiles: map[string]googleBusinessProfile{
		"33333333-3333-3333-3333-333333333333": {AccountID: "123", LocationID: "456"},
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/imoveis/"+property+"/avaliacoes-google", nil)
	req.SetPathValue("id", property)
	rec := httptest.NewRecorder()
	app.listGoogleAvaliacoes(rec, req)
	var body googleReviewsResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Enabled {
		t.Fatalf("perfil de outra empresa não deve ser exibido: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("resposta pública não deve ser armazenada pelo navegador")
	}
}

func TestGoogleReviewsResponseAndUnavailable(t *testing.T) {
	const property = "22222222-2222-2222-2222-222222222222"
	const company = "11111111-1111-1111-1111-111111111111"
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fmt.Fprint(w, `{"access_token":"secret-token","expires_in":3600}`)
		case "/v4/accounts/123/locations/456/reviews":
			fmt.Fprint(w, `{"averageRating":5,"totalReviewCount":1,"reviews":[{"reviewId":"a","starRating":"FIVE","reviewer":{"displayName":"Ana"}}]}`)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer google.Close()
	app := empresaTestApp(t, func(string, []driver.NamedValue) ([][]driver.Value, error) {
		return [][]driver.Value{{company, "Empresa A"}}, nil
	})
	app.googleReviews = &googleBusinessClient{
		profiles: map[string]googleBusinessProfile{company: {
			AccountID: "123", LocationID: "456", ReviewURL: "https://g.page/r/example/review",
		}},
		httpClient: google.Client(), tokenURL: google.URL + "/token", reviewsBase: google.URL + "/v4",
	}
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetPathValue("id", property)
		rec := httptest.NewRecorder()
		app.listGoogleAvaliacoes(rec, req)
		return rec
	}
	rec := request()
	var response googleReviewsResponse
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &response) != nil ||
		!response.Enabled || !response.Available || response.CompanyName != "Empresa A" ||
		response.Total != 1 || len(response.Avaliacoes) != 1 || response.Avaliacoes[0].Nota != 5 {
		t.Fatalf("resposta inválida: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-token") {
		t.Fatal("token exposto")
	}
	app.googleReviews.reviewsBase = google.URL + "/unavailable"
	app.googleReviews.cache = nil
	rec = request()
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "secret-token") {
		t.Fatalf("falha Google não tratada: %d %s", rec.Code, rec.Body.String())
	}
}

func TestGoogleBusinessTakesPriorityOverPlaces(t *testing.T) {
	const property = "22222222-2222-2222-2222-222222222222"
	const company = "11111111-1111-1111-1111-111111111111"
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fmt.Fprint(w, `{"access_token":"test-token","expires_in":3600}`)
		case "/v4/accounts/123/locations/456/reviews":
			fmt.Fprint(w, `{"averageRating":5,"totalReviewCount":1,"reviews":[]}`)
		default:
			t.Errorf("consulta inesperada: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer google.Close()
	app := empresaTestApp(t, func(query string, _ []driver.NamedValue) ([][]driver.Value, error) {
		if strings.Contains(query, "JOIN empresas") {
			return [][]driver.Value{{company, "Empresa A"}}, nil
		}
		if strings.Contains(query, "FROM imoveis") {
			return [][]driver.Value{{"Recanto Uba"}}, nil
		}
		t.Fatalf("consulta inesperada: %s", query)
		return nil, nil
	})
	app.googleReviews = &googleBusinessClient{
		profiles:   map[string]googleBusinessProfile{company: {AccountID: "123", LocationID: "456", PlaceID: testPlacesID}},
		httpClient: google.Client(), tokenURL: google.URL + "/token", reviewsBase: google.URL + "/v4",
	}
	app.googlePlaces = &googlePlacesClient{profiles: map[string]googlePlacesProfile{
		property: {PlaceID: testPlacesID, Name: "Recanto Uba"},
	}}
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetPathValue("id", property)
		rec := httptest.NewRecorder()
		app.listGoogleAvaliacoes(rec, req)
		return rec
	}
	rec := request()
	var business googleReviewsResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &business) != nil ||
		!business.Available || business.CompanyName != "Empresa A" || strings.Contains(rec.Body.String(), `"source":"places"`) {
		t.Fatalf("Perfil da Empresa deveria ter prioridade: %d %s", rec.Code, rec.Body.String())
	}
	app.googleReviews.profiles[company] = googleBusinessProfile{AccountID: "123", LocationID: "789", PlaceID: "different"}
	rec = request()
	var places googlePlacesResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &places) != nil ||
		places.Source != "places" || places.Available || places.CompanyName != "Recanto Uba" {
		t.Fatalf("Places deveria ser usado quando o perfil OAuth é diferente: %d %s", rec.Code, rec.Body.String())
	}
}

func TestGooglePublicURL(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"https://g.page/r/example/review", "https://g.page/r/example/review"},
		{"https://search.google.com/local/writereview?placeid=abc", "https://search.google.com/local/writereview?placeid=abc"},
		{"http://google.com", ""},
		{"https://google.com.example.org", ""},
		{"https://google.com@evil.example", ""},
		{"javascript:alert(1)", ""},
	} {
		if got := googlePublicURL(tc.raw); got != tc.want {
			t.Errorf("googlePublicURL(%q) = %q, esperado %q", tc.raw, got, tc.want)
		}
	}
}

func TestGooglePageTokenBoundToProfile(t *testing.T) {
	client := &googleBusinessClient{refreshToken: "segredo-de-teste"}
	profile := googleBusinessProfile{AccountID: "123", LocationID: "456"}
	other := googleBusinessProfile{AccountID: "123", LocationID: "789"}
	signed := client.encodePageToken(profile, "next & page")
	if token, ok := client.decodePageToken(profile, signed); !ok || token != "next & page" {
		t.Fatal("token válido não foi recuperado")
	}
	if _, ok := client.decodePageToken(other, signed); ok {
		t.Fatal("token de outra empresa foi aceito")
	}
	if _, ok := client.decodePageToken(profile, signed+"x"); ok {
		t.Fatal("token alterado foi aceito")
	}
}
