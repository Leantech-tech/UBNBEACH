package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// O vínculo é por imóvel para não atribuir as avaliações a outros imóveis da empresa.
//
//go:embed google_places_profiles.json
var defaultGooglePlacesProfiles []byte

type googlePlacesProfile struct {
	PlaceID string `json:"placeId"`
	Name    string `json:"name"`
}

type googlePlacesClient struct {
	key          string
	monthlyLimit int
	profiles     map[string]googlePlacesProfile
	httpClient   *http.Client
	baseURL      string
}

type googlePlacesAttribution struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type googlePlacesResponse struct {
	googleReviewsResponse
	Source       string                    `json:"source"`
	Limited      bool                      `json:"limited,omitempty"`
	Attributions []googlePlacesAttribution `json:"attributions,omitempty"`
}

var googlePlaceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,512}$`)

func parseGooglePlacesProfiles(raw []byte) (map[string]googlePlacesProfile, error) {
	var input map[string]googlePlacesProfile
	if err := json.Unmarshal(raw, &input); err != nil || input == nil {
		return nil, errors.New("configuração de perfis Places inválida")
	}
	profiles := make(map[string]googlePlacesProfile, len(input))
	for id, profile := range input {
		id = strings.ToLower(strings.TrimSpace(id))
		profile.PlaceID = strings.TrimSpace(profile.PlaceID)
		profile.Name = strings.TrimSpace(profile.Name)
		if !isUUID(id) || !googlePlaceIDPattern.MatchString(profile.PlaceID) || len(profile.Name) > 200 {
			return nil, errors.New("vínculo de imóvel e Place ID inválido")
		}
		profiles[id] = profile
	}
	return profiles, nil
}

func googlePlacesClientFromEnv() *googlePlacesClient {
	profiles, err := parseGooglePlacesProfiles(defaultGooglePlacesProfiles)
	if err != nil {
		log.Print("AVISO: perfis padrão do Google Places inválidos")
		return nil
	}
	if raw := strings.TrimSpace(os.Getenv("GOOGLE_PLACES_PROFILES")); raw != "" {
		extra, err := parseGooglePlacesProfiles([]byte(raw))
		if err != nil {
			log.Print("AVISO: GOOGLE_PLACES_PROFILES inválido; Places desativado")
			return nil
		}
		for id, profile := range extra {
			profiles[id] = profile
		}
	}
	limit := 800
	key := strings.TrimSpace(os.Getenv("GOOGLE_PLACES_API_KEY"))
	if raw := strings.TrimSpace(os.Getenv("GOOGLE_PLACES_MONTHLY_LIMIT")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000 {
			log.Print("AVISO: limite Places inválido; consultas à API desativadas")
			key = ""
		} else {
			limit = n
		}
	}
	return &googlePlacesClient{
		key: key, monthlyLimit: limit, profiles: profiles,
		httpClient: &http.Client{
			Timeout: 6 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		baseURL: "https://places.googleapis.com/v1/places/",
	}
}

// A reserva é persistente e atômica entre processos. Contamos também falhas
// para que novas tentativas nunca ultrapassem o limite local por acidente.
func ensureGooglePlacesUsageTable(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS google_places_usage (
			billing_month date PRIMARY KEY,
			requests integer NOT NULL CHECK (requests >= 0)
		)`)
	return err
}

func (c *googlePlacesClient) reserveRequest(ctx context.Context, db *sql.DB) (bool, error) {
	if c.monthlyLimit < 1 || c.monthlyLimit > 1000 {
		return false, errors.New("limite Places inválido")
	}
	var count int
	err := db.QueryRowContext(ctx, `
		INSERT INTO google_places_usage (billing_month, requests)
		VALUES (date_trunc('month', CURRENT_TIMESTAMP AT TIME ZONE 'America/Los_Angeles')::date, 1)
		ON CONFLICT (billing_month) DO UPDATE SET requests = google_places_usage.requests + 1
		WHERE google_places_usage.requests < $1
		RETURNING requests`, c.monthlyLimit).Scan(&count)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func googlePlacesPhotoURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "googleusercontent.com" || strings.HasSuffix(host, ".googleusercontent.com") ||
		host == "ggpht.com" || strings.HasSuffix(host, ".ggpht.com") {
		return u.String()
	}
	return ""
}

func googlePlacesAttributionURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Port() != "" {
		return ""
	}
	return u.String()
}

func googlePlacesLinks(profile googlePlacesProfile) (string, string) {
	query := url.Values{"api": {"1"}, "query": {profile.Name}, "query_place_id": {profile.PlaceID}}
	mapsURL := "https://www.google.com/maps/search/?" + query.Encode()
	reviewURL := "https://search.google.com/local/writereview?" + url.Values{"placeid": {profile.PlaceID}}.Encode()
	return mapsURL, reviewURL
}

type googlePlacesWireText struct {
	Text string `json:"text"`
}

type googlePlacesWire struct {
	ID          string               `json:"id"`
	DisplayName googlePlacesWireText `json:"displayName"`
	Rating      float64              `json:"rating"`
	ReviewCount int                  `json:"userRatingCount"`
	MapsURL     string               `json:"googleMapsUri"`
	Reviews     []struct {
		Name         string               `json:"name"`
		Rating       float64              `json:"rating"`
		Text         googlePlacesWireText `json:"text"`
		OriginalText googlePlacesWireText `json:"originalText"`
		PublishTime  string               `json:"publishTime"`
		MapsURL      string               `json:"googleMapsUri"`
		Author       struct {
			Name     string `json:"displayName"`
			URI      string `json:"uri"`
			PhotoURI string `json:"photoUri"`
		} `json:"authorAttribution"`
	} `json:"reviews"`
	Attributions []struct {
		Provider string `json:"provider"`
		URI      string `json:"providerUri"`
	} `json:"attributions"`
}

func (c *googlePlacesClient) placeDetails(ctx context.Context, profile googlePlacesProfile) (googlePlacesResponse, error) {
	var response googlePlacesResponse
	if !googlePlaceIDPattern.MatchString(profile.PlaceID) || c.key == "" {
		return response, errors.New("configuração Places inválida")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+url.PathEscape(profile.PlaceID), nil)
	if err != nil {
		return response, errors.New("solicitação Places inválida")
	}
	req.Header.Set("X-Goog-Api-Key", c.key)
	req.Header.Set("X-Goog-FieldMask", "id,displayName,rating,userRatingCount,reviews,googleMapsUri,attributions")
	res, err := c.httpClient.Do(req)
	if err != nil {
		return response, errors.New("Google Places indisponível")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return response, fmt.Errorf("Google Places HTTP %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil || len(raw) > 2<<20 {
		return response, errors.New("resposta Places inválida")
	}
	var wire googlePlacesWire
	if json.Unmarshal(raw, &wire) != nil || wire.ID != profile.PlaceID {
		return response, errors.New("resposta Places inválida")
	}
	name := profile.Name
	if name == "" {
		name = wire.DisplayName.Text
	}
	profile.Name = name
	mapsURL, reviewURL := googlePlacesLinks(profile)
	if sourceURL := googlePublicURL(wire.MapsURL); sourceURL != "" {
		mapsURL = sourceURL
	}
	response = googlePlacesResponse{
		Source: "places",
		googleReviewsResponse: googleReviewsResponse{
			Enabled: true, Available: true, CompanyName: name, MapsURL: mapsURL, ReviewURL: reviewURL,
			googleReviewsPage: googleReviewsPage{Media: wire.Rating, Total: wire.ReviewCount, Avaliacoes: []googleReview{}},
		},
	}
	for _, review := range wire.Reviews {
		if len(response.Avaliacoes) == 5 {
			break
		}
		nota := int(math.Round(review.Rating))
		if nota < 1 || nota > 5 {
			continue
		}
		author := strings.TrimSpace(review.Author.Name)
		if author == "" {
			author = "Usuário do Google"
		}
		comment := review.OriginalText.Text
		if comment == "" {
			comment = review.Text.Text
		}
		response.Avaliacoes = append(response.Avaliacoes, googleReview{
			ID: review.Name, Nome: author, Nota: nota, Comentario: comment, Data: review.PublishTime,
			AuthorURL: googlePublicURL(review.Author.URI), AuthorPhotoURL: googlePlacesPhotoURL(review.Author.PhotoURI),
			SourceURL: googlePublicURL(review.MapsURL),
		})
	}
	for _, attribution := range wire.Attributions {
		if name := strings.TrimSpace(attribution.Provider); name != "" {
			response.Attributions = append(response.Attributions, googlePlacesAttribution{Name: name, URL: googlePlacesAttributionURL(attribution.URI)})
		}
	}
	return response, nil
}

func (a *App) listPlacesAvaliacoes(w http.ResponseWriter, r *http.Request, id string, profile googlePlacesProfile) {
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco indisponível"})
		return
	}
	var propertyName string
	var err error
	if r.PathValue("empresa") == "1" {
		err = a.DB().QueryRowContext(r.Context(), `
			SELECT coalesce(nullif(nome_fantasia, ''), razao_social, '') FROM empresas WHERE id = $1::uuid`, id).Scan(&propertyName)
	} else {
		err = a.DB().QueryRowContext(r.Context(), `
			SELECT coalesce(titulo, '') FROM imoveis WHERE id = $1::uuid AND status = 'ATIVO'`, id).Scan(&propertyName)
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "imóvel não encontrado"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco indisponível"})
		return
	}
	if profile.Name == "" {
		profile.Name = propertyName
	}
	mapsURL, reviewURL := googlePlacesLinks(profile)
	response := googlePlacesResponse{
		Source:                "places",
		googleReviewsResponse: googleReviewsResponse{Enabled: true, CompanyName: profile.Name, MapsURL: mapsURL, ReviewURL: reviewURL},
	}
	if a.googlePlaces.key == "" {
		writeJSON(w, http.StatusOK, response)
		return
	}
	if r.URL.Query().Get("pagina") != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "página inválida"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	defer cancel()
	allowed, err := a.googlePlaces.reserveRequest(ctx, a.DB())
	if err != nil {
		log.Print("AVISO: controle de uso do Google Places indisponível; consulta bloqueada")
		writeJSON(w, http.StatusServiceUnavailable, response)
		return
	}
	if !allowed {
		response.Limited = true
		writeJSON(w, http.StatusTooManyRequests, response)
		return
	}
	result, err := a.googlePlaces.placeDetails(ctx, profile)
	if err != nil {
		log.Printf("AVISO: falha ao consultar Google Places: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, response)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
