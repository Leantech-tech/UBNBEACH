package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// listEmpresaAvaliacoes returns ratings left for a company on this site.
func (a *App) listEmpresaAvaliacoes(w http.ResponseWriter, r *http.Request) {
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco indisponível"})
		return
	}
	companyID := r.PathValue("id")
	if !isUUID(companyID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "empresa não encontrada"})
		return
	}
	rows, err := a.DB().QueryContext(r.Context(), `
		SELECT id, nome, nota, coalesce(comentario, ''), created_at
		FROM avaliacoes_empresas
		WHERE empresa_id = $1::uuid
		ORDER BY created_at DESC`, companyID)
	if err != nil {
		respondError(w, err)
		return
	}
	defer rows.Close()
	result := AvaliacoesResponse{Distribuicao: map[int]int{1: 0, 2: 0, 3: 0, 4: 0, 5: 0}, Avaliacoes: []AvaliacaoDTO{}}
	var sum int
	for rows.Next() {
		var review AvaliacaoDTO
		var createdAt string
		if err := rows.Scan(&review.ID, &review.Nome, &review.Nota, &review.Comentario, &createdAt); err != nil {
			respondError(w, err)
			return
		}
		review.Data = createdAt
		result.Avaliacoes = append(result.Avaliacoes, review)
		result.Distribuicao[review.Nota]++
		sum += review.Nota
	}
	if err := rows.Err(); err != nil {
		respondError(w, err)
		return
	}
	result.Total = len(result.Avaliacoes)
	if result.Total > 0 {
		result.Media = float64(sum) / float64(result.Total)
	}
	writeJSON(w, http.StatusOK, result)
}

// createEmpresaAvaliacao stores a new review against a company UUID.
func (a *App) createEmpresaAvaliacao(w http.ResponseWriter, r *http.Request) {
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco indisponível"})
		return
	}
	companyID := r.PathValue("id")
	if !isUUID(companyID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "empresa não encontrada"})
		return
	}
	var input struct {
		Nome       string `json:"nome"`
		Nota       int    `json:"nota"`
		Comentario string `json:"comentario"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "corpo inválido"})
		return
	}
	input.Nome = strings.TrimSpace(input.Nome)
	input.Comentario = strings.TrimSpace(input.Comentario)
	if input.Nome == "" || len(input.Nome) > 100 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "informe um nome com até 100 caracteres"})
		return
	}
	if input.Nota < 1 || input.Nota > 5 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "nota deve ser entre 1 e 5"})
		return
	}
	if len(input.Comentario) > 500 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "comentário deve ter até 500 caracteres"})
		return
	}
	var id string
	err := a.DB().QueryRowContext(r.Context(), `
		INSERT INTO avaliacoes_empresas (empresa_id, nome, nota, comentario)
		VALUES ($1::uuid, $2, $3, $4)
		RETURNING id`, companyID, input.Nome, input.Nota, input.Comentario).Scan(&id)
	if err != nil {
		respondError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id, "message": "avaliação registrada"})
}

// listEmpresaGoogleAvaliacoes resolves the Google profile directly by company.
func (a *App) listEmpresaGoogleAvaliacoes(w http.ResponseWriter, r *http.Request) {
	if a.DB() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "banco indisponível"})
		return
	}
	companyID := r.PathValue("id")
	if !isUUID(companyID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "empresa não encontrada"})
		return
	}
	var name string
	err := a.DB().QueryRowContext(r.Context(), `
		SELECT coalesce(nullif(nome_fantasia, ''), razao_social, '')
		FROM empresas WHERE id = $1::uuid`, companyID).Scan(&name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "empresa não encontrada"})
		return
	}
	r.SetPathValue("id", companyID)
	r.SetPathValue("empresa", "1")
	a.listGoogleAvaliacoes(w, r)
}
