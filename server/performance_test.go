package main

import (
	"database/sql/driver"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNearbyBoundsContainsRadius(t *testing.T) {
	const rad = math.Pi / 180
	for _, center := range [][2]float64{{-23.5, -45.1}, {0, 179.99}, {0, -179.99}, {89.98, 45}} {
		minLat, maxLat, minLon, maxLon, wraps := nearbyBounds(center[0], center[1])
		for bearing := 0; bearing < 360; bearing++ {
			lat1, lon1 := center[0]*rad, center[1]*rad
			angle, direction := (nearbyRadiusKm/6371.0)*0.999999, float64(bearing)*rad
			lat := math.Asin(math.Sin(lat1)*math.Cos(angle) + math.Cos(lat1)*math.Sin(angle)*math.Cos(direction))
			lon := lon1 + math.Atan2(math.Sin(direction)*math.Sin(angle)*math.Cos(lat1), math.Cos(angle)-math.Sin(lat1)*math.Sin(lat))
			latDeg, lonDeg := lat/rad, math.Mod(lon/rad+540, 360)-180
			inLon := lonDeg >= minLon && lonDeg <= maxLon
			if wraps {
				inLon = lonDeg >= minLon || lonDeg <= maxLon
			}
			if latDeg < minLat || latDeg > maxLat || !inLon {
				t.Fatalf("center %v bearing %d outside bounds: %f %f", center, bearing, latDeg, lonDeg)
			}
		}
	}
}

func TestPropertyLinksOnlyReturnsPublicIndex(t *testing.T) {
	app := empresaTestApp(t, func(query string, args []driver.NamedValue) ([][]driver.Value, error) {
		if !strings.Contains(query, "i.status = 'ATIVO'") || strings.Contains(query, "imovel_midias") || len(args) != 0 {
			t.Fatalf("unexpected query: %s %v", query, args)
		}
		return [][]driver.Value{{"property", "Casa", "company"}}, nil
	})
	w := httptest.NewRecorder()
	app.listImovelLinks(w, httptest.NewRequest(http.MethodGet, "/api/imoveis/links", nil))
	var links []ImovelLinkDTO
	if err := json.Unmarshal(w.Body.Bytes(), &links); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || len(links) != 1 || links[0].ID != "property" || links[0].EmpresaID != "company" {
		t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
	}
}

func TestPhotoSummaryQueriesOnlyCovers(t *testing.T) {
	for _, coverOnly := range []bool{true, false} {
		app := empresaTestApp(t, func(query string, _ []driver.NamedValue) ([][]driver.Value, error) {
			if strings.Contains(query, "DISTINCT ON (imovel_id)") != coverOnly {
				t.Fatalf("incorrect photo query for coverOnly=%v: %s", coverOnly, query)
			}
			return [][]driver.Value{{"property", "/photo.jpg", "Sala"}}, nil
		})
		photos := []ImovelDTO{{ID: "property"}}
		err := app.attachPhotos(httptest.NewRequest(http.MethodGet, "/", nil), photos, map[string]int{"property": 0}, []string{"property"}, coverOnly)
		if err != nil || len(photos[0].Images) != 1 || len(photos[0].ImageDetails) != 1 {
			t.Fatalf("photo query: %+v, %v", photos, err)
		}
	}
}

func TestPropertyDetailFiltersByCompanyWithoutExtraLookup(t *testing.T) {
	const propertyID = "11111111-1111-1111-1111-111111111111"
	const companyID = "22222222-2222-2222-2222-222222222222"
	queries := 0
	app := empresaTestApp(t, func(query string, args []driver.NamedValue) ([][]driver.Value, error) {
		queries++
		if !strings.Contains(query, "AND i.id = $1::uuid") ||
			!strings.Contains(query, "AND i.empresa_id = $2::uuid") ||
			len(args) != 2 || args[0].Value != propertyID || args[1].Value != companyID {
			t.Fatalf("unexpected query: %s %v", query, args)
		}
		return nil, nil
	})
	r := httptest.NewRequest(http.MethodGet, "/api/imoveis/"+propertyID+"?empresa_id="+companyID, nil)
	r.SetPathValue("id", propertyID)
	w := httptest.NewRecorder()
	app.getImovel(w, r)
	if w.Code != http.StatusNotFound || queries != 1 {
		t.Fatalf("status %d, queries %d", w.Code, queries)
	}
}

func TestPropertySummaryLoadsPhotosAndAmenities(t *testing.T) {
	app := empresaTestApp(t, func(query string, _ []driver.NamedValue) ([][]driver.Value, error) {
		switch {
		case strings.Contains(query, "FROM imovel_midias"):
			return [][]driver.Value{{"property", "/capa.jpg", "Sala"}}, nil
		case strings.Contains(query, "FROM imovel_comodidades"):
			return [][]driver.Value{{"property", "Wi-Fi"}}, nil
		case strings.Contains(query, "FROM avaliacoes"):
			return [][]driver.Value{{"property", 4.5, int64(2), int64(1)}}, nil
		default:
			row := make([]driver.Value, 41)
			row[0], row[1], row[2] = "property", "001", "Casa"
			row[38], row[39], row[40] = "Empresa", "", "company"
			return [][]driver.Value{row}, nil
		}
	})
	items, err := app.fetchImoveis(httptest.NewRequest(http.MethodGet, "/", nil), "", "", true)
	if err != nil || len(items) != 1 || len(items[0].Images) != 1 || len(items[0].Amenities) != 1 ||
		items[0].RatingMedia != 4.5 || items[0].RatingTotal != 2 || items[0].RatingRecent != 1 {
		t.Fatalf("summary: %+v, %v", items, err)
	}
}

func TestOSMInsertBatch(t *testing.T) {
	query, args := osmInsertBatch([]nearbyPlace{{ID: "node/1", Name: "A"}, {ID: "node/2", Name: "B"}})
	if !strings.Contains(query, "($1,$2,$3,$4,$5,$6,$7,$8),($9,$10,$11,$12,$13,$14,$15,$16)") ||
		len(args) != 16 || args[0] != "node/1" || args[8] != "node/2" {
		t.Fatalf("unexpected batch: %s %v", query, args)
	}
}
