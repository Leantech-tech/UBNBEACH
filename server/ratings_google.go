package main

import (
	"context"
	"strings"
	"sync"
	"time"
)

const googleRatingTTL = 6 * time.Hour
const googleRatingFailureTTL = time.Minute

type cachedGoogleRating struct {
	media   float64
	total   int
	expires time.Time
}

type googleRatingCache struct {
	mu      sync.Mutex
	entries map[string]cachedGoogleRating
}

// combineRatings calcula a média ponderada entre as avaliações do site e do
// Google. Sem uma das origens, usa apenas a disponível.
func combineRatings(localMedia float64, localTotal int, googleMedia float64, googleTotal int) (float64, int) {
	total := localTotal + googleTotal
	if total <= 0 {
		return 0, 0
	}
	media := (localMedia*float64(localTotal) + googleMedia*float64(googleTotal)) / float64(total)
	return media, total
}

func (a *App) hasGoogleRatingSource(imovelID, empresaID string) bool {
	if a.googlePlaces != nil {
		if _, ok := a.googlePlaces.profiles[strings.ToLower(imovelID)]; ok {
			return true
		}
	}
	if a.googleReviews != nil && empresaID != "" {
		if _, ok := a.googleReviews.profiles[strings.ToLower(empresaID)]; ok {
			return true
		}
	}
	return false
}

// googleAggregate busca a nota e o total de avaliações do Google do imóvel
// (preferindo o vínculo direto do Places) ou da empresa, com cache longo para
// não consumir a cota mensal a cada listagem do catálogo.
func (a *App) googleAggregate(ctx context.Context, imovelID, empresaID string) (float64, int, bool) {
	now := time.Now()
	a.ratingCache.mu.Lock()
	if entry, ok := a.ratingCache.entries[imovelID]; ok && now.Before(entry.expires) {
		a.ratingCache.mu.Unlock()
		if entry.total > 0 {
			return entry.media, entry.total, true
		}
		return 0, 0, false
	}
	a.ratingCache.mu.Unlock()

	media, total, ok := a.fetchGoogleAggregate(ctx, imovelID, empresaID)
	entry := cachedGoogleRating{media: media, total: total, expires: now.Add(googleRatingTTL)}
	if !ok || total <= 0 {
		entry = cachedGoogleRating{expires: now.Add(googleRatingFailureTTL)}
	}
	a.ratingCache.mu.Lock()
	if a.ratingCache.entries == nil {
		a.ratingCache.entries = make(map[string]cachedGoogleRating)
	}
	if len(a.ratingCache.entries) >= 256 {
		for key, cached := range a.ratingCache.entries {
			if !now.Before(cached.expires) {
				delete(a.ratingCache.entries, key)
			}
		}
	}
	a.ratingCache.entries[imovelID] = entry
	a.ratingCache.mu.Unlock()
	return entry.media, entry.total, entry.total > 0
}

func (a *App) fetchGoogleAggregate(ctx context.Context, imovelID, empresaID string) (float64, int, bool) {
	var placesProfile googlePlacesProfile
	var hasPlacesProfile bool
	if a.googlePlaces != nil {
		placesProfile, hasPlacesProfile = a.googlePlaces.profiles[strings.ToLower(imovelID)]
	}
	if hasPlacesProfile {
		if a.googlePlaces.key == "" || a.DB() == nil {
			return 0, 0, false
		}
		allowed, err := a.googlePlaces.reserveRequest(ctx, a.DB())
		if err != nil || !allowed {
			return 0, 0, false
		}
		response, err := a.googlePlaces.placeDetails(ctx, placesProfile)
		if err != nil || !response.Available || response.Total <= 0 {
			return 0, 0, false
		}
		return response.Media, response.Total, true
	}
	if a.googleReviews == nil || empresaID == "" {
		return 0, 0, false
	}
	profile, ok := a.googleReviews.profiles[strings.ToLower(empresaID)]
	if !ok {
		return 0, 0, false
	}
	page, err := a.googleReviews.reviews(ctx, profile, "")
	if err != nil || page.Total <= 0 {
		return 0, 0, false
	}
	return page.Media, page.Total, true
}

// attachGoogleRatings incorpora as avaliações do Google às médias dos imóveis.
// Falhas são ignoradas para manter a nota do site disponível.
func (a *App) attachGoogleRatings(ctx context.Context, out []ImovelDTO) {
	if len(out) == 0 {
		return
	}
	var wg sync.WaitGroup
	for i := range out {
		if !a.hasGoogleRatingSource(out[i].ID, out[i].EmpresaID) {
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			media, total, ok := a.googleAggregate(callCtx, out[i].ID, out[i].EmpresaID)
			if !ok || total <= 0 {
				return
			}
			combinedMedia, combinedTotal := combineRatings(out[i].RatingMedia, out[i].RatingTotal, media, total)
			out[i].RatingMedia = combinedMedia
			out[i].RatingTotal = combinedTotal
		}(i)
	}
	wg.Wait()
}
