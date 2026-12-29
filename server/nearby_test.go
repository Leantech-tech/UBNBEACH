package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestHiddenPropertyNearbyResponseHidesDistanceAndCoordinates(t *testing.T) {
	places := []nearbyPlace{
		{ID: "near", Name: "Z", DistanceKm: 0.1, Latitude: -23.5, Longitude: -45.1},
		{ID: "far", Name: "A", DistanceKm: 9.5, Latitude: -23.6, Longitude: -45.2},
	}
	public := publicNearbyPlaces(places, true)
	if public[0].ID != "near" || public[0].DistanceKm != 0 || public[1].DistanceKm != 0 {
		t.Fatalf("hidden response lost proximity order or exposed distance: %+v", public)
	}
	encoded, err := json.Marshal(public)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "latitude") || strings.Contains(string(encoded), "longitude") || strings.Contains(string(encoded), "distanceKm") {
		t.Fatalf("public nearby response exposes private coordinates or distance: %s", encoded)
	}
	if places[0].DistanceKm != 0.1 {
		t.Fatal("internal distance was modified")
	}
}

func TestGoogleMapsURLsOpenTheSelectedPlaceOrExactPin(t *testing.T) {
	placeURL, err := url.Parse(googleMapsURLForPlace("ChIJtest", "Praia Azul", "Ubatuba, SP", -23.5, -45.1))
	if err != nil {
		t.Fatal(err)
	}
	if placeURL.Host != "www.google.com" || placeURL.Query().Get("api") != "1" || placeURL.Query().Get("query_place_id") != "ChIJtest" {
		t.Fatalf("unexpected place Maps URL: %s", placeURL)
	}
	exactURL, err := url.Parse(googleMapsSearchURL("-23.5000012,-45.1000023"))
	if err != nil || exactURL.Query().Get("query") != "-23.5000012,-45.1000023" {
		t.Fatalf("exact pin URL lost coordinates: %v (%v)", exactURL, err)
	}
}

func TestGoogleMapsDirectionsUsesExactDestinationAndCurrentDeviceOrigin(t *testing.T) {
	routeURL, err := url.Parse(googleMapsDirectionsURL("-23.5000012,-45.1000023"))
	if err != nil {
		t.Fatal(err)
	}
	query := routeURL.Query()
	if routeURL.Host != "www.google.com" || routeURL.Path != "/maps/dir/" {
		t.Fatalf("unexpected Google Maps directions URL: %s", routeURL)
	}
	if query.Get("api") != "1" || query.Get("destination") != "-23.5000012,-45.1000023" || query.Get("travelmode") != "driving" {
		t.Fatalf("route URL does not contain the exact destination: %s", routeURL)
	}
	if query.Has("origin") {
		t.Fatalf("route URL should let Google use the visitor's current location: %s", routeURL)
	}
}

func TestOpenStreetMapEmbedURLShowsExactMarker(t *testing.T) {
	embedURL, err := url.Parse(openStreetMapEmbedURL(-23.5000012, -45.1000023))
	if err != nil {
		t.Fatal(err)
	}
	query := embedURL.Query()
	if embedURL.Scheme != "https" || embedURL.Host != "www.openstreetmap.org" || embedURL.Path != "/export/embed.html" {
		t.Fatalf("unexpected OpenStreetMap embed URL: %s", embedURL)
	}
	if query.Get("marker") != "-23.5000012,-45.1000023" ||
		query.Get("bbox") != "-45.1050023,-23.5035012,-45.0950023,-23.4965012" || query.Get("layer") != "mapnik" {
		t.Fatalf("map URL does not contain the exact pin: %s", embedURL)
	}
}

func TestMergeNearbyPlacesKeepsRegisteredFallbackAndDeduplicates(t *testing.T) {
	registered := []nearbyPlace{{ID: "local", Name: "Mercado", Latitude: -23.5, Longitude: -45.1, DistanceKm: 0.2, Source: "registered"}}
	if got := mergeNearbyPlaces(nil, registered); len(got) != 1 || got[0].Source != "registered" || got[0].MapsURL == "" {
		t.Fatalf("registered fallback was lost or has no Maps link: %+v", got)
	} else if u, err := url.Parse(got[0].MapsURL); err != nil || u.Query().Get("query") != "-23.5000000,-45.1000000" {
		t.Fatalf("registered place must open its exact pin, not a name search: %+v (%v)", got[0], err)
	}
	osm := []nearbyPlace{{ID: "node/1", Name: "mercado", Latitude: -23.5001, Longitude: -45.1, DistanceKm: 0.21, Source: "osm"}}
	if got := mergeNearbyPlaces(osm, registered); len(got) != 1 || got[0].Source != "osm" {
		t.Fatalf("duplicate registered point was not removed: %+v", got)
	}
}

func TestNearbyRadiusAndProximityOrder(t *testing.T) {
	if !withinNearbyRadius(0.5) || !withinNearbyRadius(5) || withinNearbyRadius(5.001) {
		t.Fatal("the 5 km boundary must include points at exactly 5 km and exclude farther ones")
	}
	osm := []nearbyPlace{
		{ID: "far", Name: "Far", DistanceKm: 4.5},
		{ID: "near", Name: "Near", DistanceKm: 0.5},
	}
	registered := []nearbyPlace{{ID: "middle", Name: "Middle", DistanceKm: 2}}
	got := mergeNearbyPlaces(osm, registered)
	if len(got) != 3 || got[0].ID != "near" || got[1].ID != "middle" || got[2].ID != "far" {
		t.Fatalf("points within 5 km must stay in proximity order: %+v", got)
	}
}

func TestVerifiedMarketReplacesUnreliableEntriesAndKeepsRadius(t *testing.T) {
	verified := verifiedNearby(-23.488, -45.104)
	if len(verified) != 3 {
		t.Fatalf("the three local markets should be within 5 km: %+v", verified)
	}
	placeIDs := map[string]string{
		"verified:supermercado-do-pai-ubatuba": "ChIJ_ZzTqUlRzZQRrv9JoQZmjlI",
		"verified:mercado-laras-enseada":       "ChIJydJfG6tXzZQR49rK-cR-tvA",
		"verified:conde-supermercado-enseada":  "ChIJ22AS79BRzZQR57K4M5kuvE4",
	}
	for _, market := range verified {
		marketURL, err := url.Parse(market.MapsURL)
		if err != nil || marketURL.Query().Get("query_place_id") != placeIDs[market.ID] || market.Category != "Mercados" || market.DistanceKm <= 0 || market.DistanceKm >= 5 {
			t.Fatalf("market must open its verified Maps place within 5 km: %+v (%v)", market, err)
		}
	}
	if far := verifiedNearby(-23.6, -45.1); len(far) != 0 {
		t.Fatalf("market outside 5 km must not appear: %+v", far)
	}
	places := []nearbyPlace{
		{ID: "bad", Name: "PcNitro Celular Informatica e Tv", DistanceKm: 0.01},
		{ID: "staden", Name: "Hans Staden", Category: "Mercados", DistanceKm: 0.02},
		{ID: "old-market", Name: "Mercado do Pai", DistanceKm: 0.03},
		{ID: "other", Name: "Mercadinho do Pier", DistanceKm: 0.05},
		{ID: "old-laras", Name: "Lara's Mercadinho e Sorveteria", DistanceKm: 0.06},
		{ID: "old-conde", Name: "Conde Supermercado 6", Category: "Mercados", DistanceKm: 0.07},
		{ID: "generic-conde", Name: "Conde Supermercados", Category: "Mercados", Latitude: -23.4900679, Longitude: -45.0884864, DistanceKm: 0.08},
	}
	got := finalizeNearbyPlaces(places, verified)
	if len(got) != 4 || got[0].ID != "other" {
		t.Fatalf("bad or duplicate point survived, or proximity order changed: %+v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i].DistanceKm < got[i-1].DistanceKm {
			t.Fatalf("markets must be ordered by distance: %+v", got)
		}
	}
}

func TestNearbyResponseCannotBePubliclyCached(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/imoveis/11111111-1111-1111-1111-111111111111/pontos-proximos", nil)
	(&App{}).listNearbyPlaces(recorder, request)
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}
