package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// A associação é explícita por empresa. Um perfil do Google pertence à
// empresa, e não a cada imóvel do catálogo.
type googleBusinessProfile struct {
	AccountID  string `json:"accountId"`
	LocationID string `json:"locationId"`
	PlaceID    string `json:"placeId,omitempty"`
	ReviewURL  string `json:"reviewUrl,omitempty"`
	MapsURL    string `json:"mapsUrl,omitempty"`
}

type googleReview struct {
	ID             string `json:"id"`
	Nome           string `json:"nome"`
	Nota           int    `json:"nota"`
	Comentario     string `json:"comentario"`
	Data           string `json:"data"`
	AuthorURL      string `json:"authorUrl,omitempty"`
	AuthorPhotoURL string `json:"authorPhotoUrl,omitempty"`
	SourceURL      string `json:"sourceUrl,omitempty"`
}

type googleReviewsPage struct {
	Media         float64        `json:"media"`
	Total         int            `json:"total"`
	Avaliacoes    []googleReview `json:"avaliacoes"`
	NextPageToken string         `json:"nextPageToken,omitempty"`
}

type googleReviewsResponse struct {
	Enabled     bool   `json:"enabled"`
	Available   bool   `json:"available"`
	CompanyName string `json:"companyName,omitempty"`
	ReviewURL   string `json:"reviewUrl,omitempty"`
	MapsURL     string `json:"mapsUrl,omitempty"`
	googleReviewsPage
}

type cachedGooglePage struct {
	raw     []byte
	expires time.Time
}

type googleBusinessClient struct {
	clientID, clientSecret, refreshToken string
	profiles                             map[string]googleBusinessProfile
	httpClient                           *http.Client
	tokenURL, reviewsBase                string
	tokenMu                              sync.Mutex
	accessToken                          string
	tokenExpiry                          time.Time
	cacheMu                              sync.Mutex
	cache                                map[string]cachedGooglePage
}

var googleNumericID = regexp.MustCompile(`^[0-9]{1,30}$`)

// Só endereços HTTPS do Google podem ser enviados como links ao navegador.
func googlePublicURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "google.com" || strings.HasSuffix(host, ".google.com") ||
		host == "google.com.br" || strings.HasSuffix(host, ".google.com.br") ||
		host == "g.page" || host == "maps.app.goo.gl" {
		return u.String()
	}
	return ""
}

func googleBusinessClientFromEnv() *googleBusinessClient {
	id := strings.TrimSpace(os.Getenv("GOOGLE_BUSINESS_CLIENT_ID"))
	secret := strings.TrimSpace(os.Getenv("GOOGLE_BUSINESS_CLIENT_SECRET"))
	refresh := strings.TrimSpace(os.Getenv("GOOGLE_BUSINESS_REFRESH_TOKEN"))
	raw := strings.TrimSpace(os.Getenv("GOOGLE_BUSINESS_PROFILES"))
	if id == "" && secret == "" && refresh == "" && raw == "" {
		return nil
	}
	if id == "" || secret == "" || refresh == "" || raw == "" {
		log.Print("AVISO: configuração de avaliações Google incompleta; integração desativada")
		return nil
	}
	var configured map[string]googleBusinessProfile
	if err := json.Unmarshal([]byte(raw), &configured); err != nil || len(configured) == 0 {
		log.Print("AVISO: GOOGLE_BUSINESS_PROFILES inválido; integração desativada")
		return nil
	}
	profiles := make(map[string]googleBusinessProfile, len(configured))
	for companyID, profile := range configured {
		companyID = strings.ToLower(strings.TrimSpace(companyID))
		if !isUUID(companyID) || !googleNumericID.MatchString(profile.AccountID) ||
			!googleNumericID.MatchString(profile.LocationID) ||
			(profile.PlaceID != "" && !googlePlaceIDPattern.MatchString(profile.PlaceID)) {
			log.Print("AVISO: associação de perfil Google inválida; integração desativada")
			return nil
		}
		profile.ReviewURL = googlePublicURL(profile.ReviewURL)
		profile.MapsURL = googlePublicURL(profile.MapsURL)
		profiles[companyID] = profile
	}
	return &googleBusinessClient{
		clientID: id, clientSecret: secret, refreshToken: refresh, profiles: profiles,
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		tokenURL:    "https://oauth2.googleapis.com/token",
		reviewsBase: "https://mybusiness.googleapis.com/v4",
		cache:       make(map[string]cachedGooglePage),
	}
}

func (c *googleBusinessClient) token(ctx context.Context) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.accessToken != "" && time.Now().Add(time.Minute).Before(c.tokenExpiry) {
		return c.accessToken, nil
	}
	form := url.Values{
		"client_id": {c.clientID}, "client_secret": {c.clientSecret},
		"refresh_token": {c.refreshToken}, "grant_type": {"refresh_token"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("não foi possível solicitar token Google")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.httpClient.Do(req)
	if err != nil {
		return "", errors.New("Google OAuth indisponível")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Google OAuth HTTP %d", res.StatusCode)
	}
	var data struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&data) != nil ||
		data.AccessToken == "" || data.ExpiresIn <= 0 {
		return "", errors.New("resposta OAuth inválida")
	}
	c.accessToken = data.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(data.ExpiresIn) * time.Second)
	return c.accessToken, nil
}

func (c *googleBusinessClient) invalidateToken(token string) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.accessToken == token {
		c.accessToken = ""
	}
}

type googleWireReview struct {
	ReviewID   string `json:"reviewId"`
	StarRating string `json:"starRating"`
	Comment    string `json:"comment"`
	CreateTime string `json:"createTime"`
	Reviewer   struct {
		DisplayName string `json:"displayName"`
		IsAnonymous bool   `json:"isAnonymous"`
	} `json:"reviewer"`
}

func googleStars(rating string) int {
	return map[string]int{"ONE": 1, "TWO": 2, "THREE": 3, "FOUR": 4, "FIVE": 5}[rating]
}

// Os tokens de página são vinculados ao perfil. Assim, o navegador não pode
// enviar tokens arbitrários ao Google ou reutilizá-los para outra empresa.
func (c *googleBusinessClient) pageSignature(profile googleBusinessProfile, payload string) []byte {
	mac := hmac.New(sha256.New, []byte(c.refreshToken))
	fmt.Fprintf(mac, "%s\n%s\n%s", profile.AccountID, profile.LocationID, payload)
	return mac.Sum(nil)
}

func (c *googleBusinessClient) encodePageToken(profile googleBusinessProfile, token string) string {
	if token == "" {
		return ""
	}
	payload := base64.RawURLEncoding.EncodeToString([]byte(token))
	return payload + "." + base64.RawURLEncoding.EncodeToString(c.pageSignature(profile, payload))
}

func (c *googleBusinessClient) decodePageToken(profile googleBusinessProfile, signed string) (string, bool) {
	if signed == "" {
		return "", true
	}
	if len(signed) > 8192 {
		return "", false
	}
	payload, signature, ok := strings.Cut(signed, ".")
	if !ok {
		return "", false
	}
	got, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || !hmac.Equal(got, c.pageSignature(profile, payload)) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || len(raw) == 0 || len(raw) > 4096 {
		return "", false
	}
	return string(raw), true
}

func decodeGoogleReviewsPage(raw []byte) (googleReviewsPage, error) {
	var wire struct {
		Reviews          []googleWireReview `json:"reviews"`
		AverageRating    float64            `json:"averageRating"`
		TotalReviewCount int                `json:"totalReviewCount"`
		NextPageToken    string             `json:"nextPageToken"`
	}
	if json.Unmarshal(raw, &wire) != nil {
		return googleReviewsPage{}, errors.New("resposta de avaliações Google inválida")
	}
	page := googleReviewsPage{
		Media: wire.AverageRating, Total: wire.TotalReviewCount,
		NextPageToken: wire.NextPageToken, Avaliacoes: []googleReview{},
	}
	for _, review := range wire.Reviews {
		nota := googleStars(review.StarRating)
		if nota == 0 {
			continue
		}
		name := strings.TrimSpace(review.Reviewer.DisplayName)
		if name == "" || review.Reviewer.IsAnonymous {
			name = "Usuário do Google"
		}
		page.Avaliacoes = append(page.Avaliacoes, googleReview{
			ID: review.ReviewID, Nome: name, Nota: nota,
			Comentario: review.Comment, Data: review.CreateTime,
		})
	}
	return page, nil
}

func (c *googleBusinessClient) reviews(ctx context.Context, profile googleBusinessProfile, pageToken string) (googleReviewsPage, error) {
	var empty googleReviewsPage
	key := profile.AccountID + "/" + profile.LocationID + "/" + pageToken
	c.cacheMu.Lock()
	if entry, ok := c.cache[key]; ok && time.Now().Before(entry.expires) {
		c.cacheMu.Unlock()
		return decodeGoogleReviewsPage(entry.raw)
	}
	c.cacheMu.Unlock()

	query := url.Values{"pageSize": {"50"}, "orderBy": {"updateTime desc"}}
	if pageToken != "" {
		query.Set("pageToken", pageToken)
	}
	endpoint := fmt.Sprintf("%s/accounts/%s/locations/%s/reviews?%s",
		c.reviewsBase, profile.AccountID, profile.LocationID, query.Encode())
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.token(ctx)
		if err != nil {
			return empty, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return empty, errors.New("solicitação Google inválida")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := c.httpClient.Do(req)
		if err != nil {
			return empty, errors.New("avaliações Google indisponíveis")
		}
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 {
			res.Body.Close()
			c.invalidateToken(token)
			continue
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return empty, fmt.Errorf("avaliações Google HTTP %d", res.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
		res.Body.Close()
		if err != nil || len(raw) > 4<<20 {
			return empty, errors.New("resposta de avaliações Google inválida")
		}
		page, err := decodeGoogleReviewsPage(raw)
		if err != nil {
			return empty, err
		}
		// Guarda a resposta original temporariamente para reduzir consultas.
		c.cacheMu.Lock()
		if c.cache == nil {
			c.cache = make(map[string]cachedGooglePage)
		}
		now := time.Now()
		for k, entry := range c.cache {
			if !now.Before(entry.expires) {
				delete(c.cache, k)
			}
		}
		if len(c.cache) >= 128 {
			for k := range c.cache {
				delete(c.cache, k)
				break
			}
		}
		expires := now.Add(time.Minute)
		c.cache[key] = cachedGooglePage{raw: raw, expires: expires}
		c.cacheMu.Unlock()
		time.AfterFunc(time.Minute, func() {
			c.cacheMu.Lock()
			defer c.cacheMu.Unlock()
			if entry, ok := c.cache[key]; ok && entry.expires.Equal(expires) {
				delete(c.cache, key)
			}
		})
		return page, nil
	}
	return empty, errors.New("autorização Google indisponível")
}

// listGoogleAvaliacoes resolve o perfil pelo vínculo real do imóvel no banco.
// O navegador não pode escolher outro perfil fornecendo um ID do Google.
func (a *App) listGoogleAvaliacoes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("id")
	companyRequest := r.PathValue("empresa") == "1"
	if !isUUID(id) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "empresa ou imóvel não encontrado"})
		return
	}
	var placesProfile googlePlacesProfile
	var hasPlacesProfile bool
	if a.googlePlaces != nil {
		placesProfile, hasPlacesProfile = a.googlePlaces.profiles[strings.ToLower(id)]
	}
	if a.googleReviews == nil {
		if hasPlacesProfile {
			a.listPlacesAvaliacoes(w, r, id, placesProfile)
			return
		}
		writeJSON(w, http.StatusOK, googleReviewsResponse{})
		return
	}
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco indisponível"})
		return
	}
	var companyID, companyName string
	var err error
	if companyRequest {
		err = a.DB().QueryRowContext(r.Context(), `
			SELECT id::text, coalesce(nullif(nome_fantasia, ''), razao_social, '')
			FROM empresas WHERE id = $1::uuid`, id).Scan(&companyID, &companyName)
	} else {
		err = a.DB().QueryRowContext(r.Context(), `
		SELECT e.id::text, coalesce(nullif(e.nome_fantasia, ''), e.razao_social, '')
		FROM imoveis i JOIN empresas e ON e.id = i.empresa_id
		WHERE i.id = $1::uuid AND i.status = 'ATIVO'`, id).Scan(&companyID, &companyName)
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "empresa ou imóvel não encontrado"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco indisponível"})
		return
	}
	profile, ok := a.googleReviews.profiles[strings.ToLower(companyID)]
	// Um imóvel associado ao Maps só usa OAuth quando os Place IDs coincidem.
	if !ok || (hasPlacesProfile && profile.PlaceID != placesProfile.PlaceID) {
		if hasPlacesProfile {
			a.listPlacesAvaliacoes(w, r, id, placesProfile)
			return
		}
		writeJSON(w, http.StatusOK, googleReviewsResponse{})
		return
	}
	pageToken, valid := a.googleReviews.decodePageToken(profile, r.URL.Query().Get("pagina"))
	if !valid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "página inválida"})
		return
	}
	response := googleReviewsResponse{
		Enabled: true, CompanyName: companyName,
		ReviewURL: profile.ReviewURL, MapsURL: profile.MapsURL,
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	page, err := a.googleReviews.reviews(ctx, profile, pageToken)
	if err != nil {
		log.Printf("AVISO: falha ao consultar avaliações Google: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, response)
		return
	}
	response.Available = true
	page.NextPageToken = a.googleReviews.encodePageToken(profile, page.NextPageToken)
	response.googleReviewsPage = page
	writeJSON(w, http.StatusOK, response)
}
