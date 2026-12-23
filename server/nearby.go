package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

const nearbyRadiusKm = 5.0

// nearbyBounds reduz a consulta a um retângulo que contém todo o raio.
// A distância exata continua sendo calculada antes de retornar cada ponto.
func nearbyBounds(lat, lon float64) (minLat, maxLat, minLon, maxLon float64, wraps bool) {
	const earthRadiusKm = 6371.0
	const radians = math.Pi / 180
	angle := nearbyRadiusKm/earthRadiusKm + 1e-10
	minLat = math.Max(-90, lat-angle/radians)
	maxLat = math.Min(90, lat+angle/radians)
	if minLat <= -90 || maxLat >= 90 {
		return minLat, maxLat, -180, 180, false
	}
	delta := math.Asin(math.Min(1, math.Sin(angle)/math.Cos(lat*radians))) / radians
	minLon, maxLon = lon-delta, lon+delta
	if minLon < -180 {
		minLon += 360
		wraps = true
	} else if maxLon > 180 {
		maxLon -= 360
		wraps = true
	}
	return
}

const nearbyCoordinateFilter = `
	AND p.latitude BETWEEN $1 AND $2
	AND (p.longitude BETWEEN $3 AND $4 OR ($5 AND (p.longitude >= $3 OR p.longitude <= $4)))`

type nearbyPlace struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Icon       string  `json:"icon"`
	Address    string  `json:"address"`
	Source     string  `json:"source,omitempty"`
	MapsURL    string  `json:"googleMapsUrl,omitempty"`
	OSMURL     string  `json:"osmUrl,omitempty"`
	Latitude   float64 `json:"-"`
	Longitude  float64 `json:"-"`
	DistanceKm float64 `json:"distanceKm,omitempty"`
}

// A localização é lida do cadastro ativo no servidor. O pin do imóvel não é
// devolvido neste resultado; para endereço oculto também omitimos distâncias.
func (a *App) listNearbyPlaces(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco de dados indisponível"})
		return
	}
	id := r.PathValue("id")
	if !isUUID(id) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "imóvel não encontrado"})
		return
	}
	var lat, lon sql.NullFloat64
	var hidden bool
	err := a.DB().QueryRowContext(r.Context(), `
		SELECT latitude, longitude, coalesce(ocultar_endereco, false)
		FROM imoveis WHERE id = $1::uuid AND status = 'ATIVO'`, id).Scan(&lat, &lon, &hidden)
	if err == sql.ErrNoRows {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "imóvel não encontrado"})
		return
	}
	if err != nil {
		respondError(w, err)
		return
	}
	if !lat.Valid || !lon.Valid || !validGeo(lat.Float64, lon.Float64) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "localização do imóvel indisponível"})
		return
	}
	registered, err := registeredNearby(r.Context(), a.DB(), lat.Float64, lon.Float64)
	if err != nil {
		respondError(w, err)
		return
	}
	places, searchErr := localOSMNearby(r.Context(), a.DB(), lat.Float64, lon.Float64)
	ready := false
	if searchErr == nil {
		searchErr = a.DB().QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM osm_pontos_interesse)`).Scan(&ready)
	}
	if searchErr != nil {
		log.Printf("AVISO: catálogo local de pontos indisponível: %v", searchErr)
	}
	combined := finalizeNearbyPlaces(mergeNearbyPlaces(places, registered), verifiedNearby(lat.Float64, lon.Float64))
	writeJSON(w, http.StatusOK, map[string]any{
		"radiusKm": nearbyRadiusKm,
		"points":   publicNearbyPlaces(combined, hidden),
		"partial":  searchErr != nil || !ready,
		"limited":  false,
	})
}

// A rota usa o pin exato em um Google Maps URL, sem publicar coordenadas como
// campos do catálogo. Sem origem explícita, o Google usa a localização do
// aparelho quando disponível.
func (a *App) redirectImovelToGoogleMaps(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco de dados indisponível"})
		return
	}
	id := r.PathValue("id")
	if !isUUID(id) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "imóvel não encontrado"})
		return
	}
	var lat, lon sql.NullFloat64
	var hidden bool
	var description, shortDescription, street, number, complement, neighborhood, city, state, zip sql.NullString
	err := a.DB().QueryRowContext(r.Context(), `
		SELECT latitude, longitude, coalesce(ocultar_endereco, false),
		       coalesce(descricao_completa, ''), coalesce(descricao_curta, ''),
		       coalesce(endereco, ''), coalesce(numero, ''), coalesce(complemento, ''),
		       coalesce(bairro, ''), coalesce(cidade, ''), coalesce(uf, ''), coalesce(cep, '')
		FROM imoveis WHERE id = $1::uuid AND status = 'ATIVO'`, id).Scan(
		&lat, &lon, &hidden, &description, &shortDescription, &street, &number,
		&complement, &neighborhood, &city, &state, &zip,
	)
	if err == sql.ErrNoRows {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "imóvel não encontrado"})
		return
	}
	if err != nil {
		respondError(w, err)
		return
	}
	destination := ""
	if lat.Valid && lon.Valid && validGeo(lat.Float64, lon.Float64) {
		destination = fmt.Sprintf("%.7f,%.7f", lat.Float64, lon.Float64)
	} else if !hidden {
		destination, _ = mapDestination(
			description.String, shortDescription.String,
			street.String, number.String, complement.String,
			neighborhood.String, city.String, state.String, zip.String, lat, lon,
		)
	}
	if destination == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "localização exata indisponível"})
		return
	}
	http.Redirect(w, r, googleMapsDirectionsURL(destination), http.StatusFound)
}

// O mapa do imóvel é incorporado pelo export oficial do OpenStreetMap, sem
// chave. A rota é aberta no Google Maps por URL, também sem chave. As
// coordenadas continuam fora dos campos JSON do catálogo.
func (a *App) getImovelMapEmbed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco de dados indisponível"})
		return
	}
	id := r.PathValue("id")
	if !isUUID(id) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "imóvel não encontrado"})
		return
	}
	var lat, lon sql.NullFloat64
	err := a.DB().QueryRowContext(r.Context(), `
		SELECT latitude, longitude
		FROM imoveis WHERE id = $1::uuid AND status = 'ATIVO'`, id).Scan(&lat, &lon)
	if err == sql.ErrNoRows {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "imóvel não encontrado"})
		return
	}
	if err != nil {
		respondError(w, err)
		return
	}
	if !lat.Valid || !lon.Valid || !validGeo(lat.Float64, lon.Float64) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "localização do imóvel indisponível"})
		return
	}
	center := fmt.Sprintf("%.7f,%.7f", lat.Float64, lon.Float64)
	mapURL := googleMapsDirectionsURL(center)
	embedURL := openStreetMapEmbedURL(lat.Float64, lon.Float64)
	writeJSON(w, http.StatusOK, map[string]string{"embedUrl": embedURL, "mapUrl": mapURL})
}

func registeredNearby(ctx context.Context, db *sql.DB, lat, lon float64) ([]nearbyPlace, error) {
	minLat, maxLat, minLon, maxLon, wraps := nearbyBounds(lat, lon)
	rows, err := db.QueryContext(ctx, `
		SELECT p.id, p.nome, coalesce(p.endereco, ''), coalesce(p.numero, ''),
		       coalesce(p.bairro, ''), coalesce(p.cidade, ''),
		       p.latitude, p.longitude, c.nome, coalesce(c.icone, '')
		FROM pontos_interesse p
		JOIN categorias_ponto_interesse c ON c.id = p.categoria_id AND c.ativo
		WHERE p.ativo AND p.publicado AND p.latitude IS NOT NULL AND p.longitude IS NOT NULL
	`+nearbyCoordinateFilter, minLat, maxLat, minLon, maxLon, wraps)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	places := []nearbyPlace{}
	for rows.Next() {
		var point nearbyPlace
		var street, number, neighborhood, city string
		if err := rows.Scan(&point.ID, &point.Name, &street, &number, &neighborhood, &city,
			&point.Latitude, &point.Longitude, &point.Category, &point.Icon); err != nil {
			return nil, err
		}
		if point.Name == "" || !validGeo(point.Latitude, point.Longitude) {
			continue
		}
		point.DistanceKm = geoDistanceKm(lat, lon, point.Latitude, point.Longitude)
		if !withinNearbyRadius(point.DistanceKm) {
			continue
		}
		point.Address = strings.Join(nonEmpty(street, number), ", ")
		if point.Address == "" {
			point.Address = strings.Join(nonEmpty(neighborhood, city), " · ")
		}
		point.Source = "registered"
		point.MapsURL = googleMapsSearchURL(fmt.Sprintf("%.7f,%.7f", point.Latitude, point.Longitude))
		places = append(places, point)
	}
	return places, rows.Err()
}

func mergeNearbyPlaces(osm, registered []nearbyPlace) []nearbyPlace {
	out := append([]nearbyPlace(nil), osm...)
	for _, point := range registered {
		if point.MapsURL == "" {
			point.MapsURL = googleMapsSearchURL(fmt.Sprintf("%.7f,%.7f", point.Latitude, point.Longitude))
		}
		duplicate := false
		for _, known := range osm {
			if strings.EqualFold(strings.TrimSpace(known.Name), strings.TrimSpace(point.Name)) &&
				geoDistanceKm(known.Latitude, known.Longitude, point.Latitude, point.Longitude) < 0.05 {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, point)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DistanceKm == out[j].DistanceKm {
			return out[i].Name < out[j].Name
		}
		return out[i].DistanceKm < out[j].DistanceKm
	})
	return out
}

// The local OSM catalog does not include every business. Keep this verified
// location independent of its weekly import, and suppress incorrect or stale
// entries from either source before returning results to visitors.
func verifiedNearby(lat, lon float64) []nearbyPlace {
	markets := []struct {
		id, name, address, placeID string
		latitude, longitude        float64
	}{
		{"verified:supermercado-do-pai-ubatuba", "Supermercado do PAI", "Av. Marginal, 2304, Perequê-Mirim, Ubatuba, SP", "ChIJ_ZzTqUlRzZQRrv9JoQZmjlI", -23.4872732, -45.1037428},
		{"verified:mercado-laras-enseada", "Mercado Lara's", "Av. Marginal, 778, Enseada, Ubatuba, SP", "ChIJydJfG6tXzZQR49rK-cR-tvA", -23.4902151, -45.0872684},
		{"verified:conde-supermercado-enseada", "Conde Supermercado 6", "Av. Marginal, 858, Enseada, Ubatuba, SP", "ChIJ22AS79BRzZQR57K4M5kuvE4", -23.4900679, -45.0884864},
	}
	verified := make([]nearbyPlace, 0, len(markets))
	for _, market := range markets {
		distance := geoDistanceKm(lat, lon, market.latitude, market.longitude)
		if !withinNearbyRadius(distance) {
			continue
		}
		verified = append(verified, nearbyPlace{
			ID: market.id, Name: market.name, Category: "Mercados", Icon: "cart", Source: "verified",
			Address: market.address, Latitude: market.latitude, Longitude: market.longitude, DistanceKm: distance,
			MapsURL: googleMapsURLForPlace(market.placeID, market.name, market.address, market.latitude, market.longitude),
		})
	}
	return verified
}

func excludedNearbyName(name string) bool {
	compact := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), " ", "")
	return strings.HasPrefix(compact, "pcnitrocelular")
}

func isVerifiedMarketName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "’", "'")
	name = strings.ReplaceAll(name, "''", "'")
	return strings.HasPrefix(name, "supermercado do pai") || strings.HasPrefix(name, "mercado do pai") ||
		strings.HasPrefix(name, "mercado lara's") || strings.HasPrefix(name, "mercadinho lara's") ||
		strings.HasPrefix(name, "lara's mercadinho") || strings.HasPrefix(name, "conde supermercado 6") ||
		strings.HasPrefix(name, "conde supermercado - enseada")
}

func isDuplicateVerifiedMarket(point nearbyPlace) bool {
	if isVerifiedMarketName(point.Name) {
		return true
	}
	return point.Category == "Mercados" &&
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(point.Name)), "conde supermercado") &&
		geoDistanceKm(point.Latitude, point.Longitude, -23.4900679, -45.0884864) < 0.2
}

func finalizeNearbyPlaces(places, verified []nearbyPlace) []nearbyPlace {
	out := make([]nearbyPlace, 0, len(places)+len(verified))
	for _, point := range places {
		if excludedNearbyName(point.Name) ||
			(point.Category == "Mercados" && strings.EqualFold(strings.TrimSpace(point.Name), "Hans Staden")) ||
			isDuplicateVerifiedMarket(point) {
			continue
		}
		out = append(out, point)
	}
	out = append(out, verified...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].DistanceKm == out[j].DistanceKm {
			return out[i].Name < out[j].Name
		}
		return out[i].DistanceKm < out[j].DistanceKm
	})
	return out
}

func publicNearbyPlaces(places []nearbyPlace, hidden bool) []nearbyPlace {
	public := append([]nearbyPlace(nil), places...)
	if !hidden {
		return public
	}
	for i := range public {
		public[i].DistanceKm = 0
	}
	return public
}

func googleMapsURLForPlace(placeID, name, address string, lat, lon float64) string {
	queryText := strings.TrimSpace(name)
	if address = strings.TrimSpace(address); address != "" {
		queryText = strings.Join(nonEmpty(queryText, address), ", ")
	}
	if queryText == "" && validGeo(lat, lon) {
		queryText = fmt.Sprintf("%.7f,%.7f", lat, lon)
	}
	query := url.Values{"api": {"1"}, "query": {queryText}}
	if placeID != "" {
		query.Set("query_place_id", placeID)
	}
	return "https://www.google.com/maps/search/?" + query.Encode()
}

func googleMapsSearchURL(queryText string) string {
	query := url.Values{"api": {"1"}, "query": {queryText}}
	return "https://www.google.com/maps/search/?" + query.Encode()
}

func googleMapsDirectionsURL(destination string) string {
	query := url.Values{
		"api":         {"1"},
		"destination": {destination},
		"travelmode":  {"driving"},
	}
	return "https://www.google.com/maps/dir/?" + query.Encode()
}

func openStreetMapEmbedURL(lat, lon float64) string {
	minLat := math.Max(-90, lat-0.006)
	maxLat := math.Min(90, lat+0.006)
	minLon := math.Max(-180, lon-0.01)
	maxLon := math.Min(180, lon+0.01)
	query := url.Values{
		"bbox":   {fmt.Sprintf("%.7f,%.7f,%.7f,%.7f", minLon, minLat, maxLon, maxLat)},
		"layer":  {"mapnik"},
		"marker": {fmt.Sprintf("%.7f,%.7f", lat, lon)},
	}
	return "https://www.openstreetmap.org/export/embed.html?" + query.Encode()
}

func validGeo(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) &&
		lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0)
}

func geoDistanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKm = 6371
	toRadians := func(degrees float64) float64 { return degrees * math.Pi / 180 }
	dLat := toRadians(lat2 - lat1)
	dLon := toRadians(lon2 - lon1)
	h := math.Pow(math.Sin(dLat/2), 2) + math.Cos(toRadians(lat1))*math.Cos(toRadians(lat2))*math.Pow(math.Sin(dLon/2), 2)
	return 2 * earthRadiusKm * math.Asin(math.Sqrt(h))
}

func withinNearbyRadius(distanceKm float64) bool {
	return distanceKm <= nearbyRadiusKm
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, strings.TrimSpace(value))
		}
	}
	return out
}
