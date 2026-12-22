package main

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

var errEmpresaAmbigua = errors.New("mais de uma empresa corresponde ao nome fantasia")

var nomeSlugPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
var telefoneAntigoPattern = regexp.MustCompile(`^\d{10,15}$`)

// resolveEmpresa procura primeiro pelo nome fantasia informado. Também aceita
// a versão do nome sem espaços, acentos e pontuação para links curtos.
func (a *App) resolveEmpresa(r *http.Request, nome string) (string, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return "", sql.ErrNoRows
	}
	id, err := a.findEmpresa(r, `lower(btrim(nome_fantasia)) = lower(btrim($1))`, nome)
	if !errors.Is(err, sql.ErrNoRows) || !nomeSlugPattern.MatchString(nome) {
		return id, err
	}

	// translate e regexp_replace estão disponíveis no PostgreSQL sem extensões.
	slug := strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(nome))
	if slug == "" {
		return "", sql.ErrNoRows
	}
	return a.findEmpresa(r, `regexp_replace(translate(lower(btrim(nome_fantasia)),
		'áàâãäåéèêëíìîïóòôõöúùûüçñýÿÁÀÂÃÄÅÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑÝŸ',
		'aaaaaaeeeeiiiiooooouuuucnyyaaaaaaeeeeiiiiooooouuuucnyy'), '[^a-z0-9]', '', 'g') = $1`, slug)
}

// findEmpresa rejeita nomes duplicados para evitar selecionar uma empresa errada.
func (a *App) findEmpresa(r *http.Request, condition, value string) (string, error) {
	rows, err := a.DB().QueryContext(r.Context(), `SELECT id::text FROM empresas WHERE `+condition+` LIMIT 2`, value)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var id string
	for rows.Next() {
		if id != "" {
			return "", errEmpresaAmbigua
		}
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if id == "" {
		return "", sql.ErrNoRows
	}
	return id, nil
}

// empresaDaRequisicao mantém os links antigos por WhatsApp funcionando durante
// a transição. Novos links usam nome_fantasia e os fluxos internos usam o ID.
func (a *App) empresaDaRequisicao(r *http.Request) (string, error) {
	q := r.URL.Query()
	if q.Has("nome_fantasia") {
		return a.resolveEmpresa(r, q.Get("nome_fantasia"))
	}
	if q.Has("empresa_id") {
		id := strings.TrimSpace(q.Get("empresa_id"))
		if !isUUID(id) {
			return "", sql.ErrNoRows
		}
		return a.findEmpresa(r, `id = $1::uuid`, id)
	}
	if q.Has("whatsapp") {
		digits := onlyDigits(q.Get("whatsapp"))
		if digits == "" {
			return "", sql.ErrNoRows
		}
		return a.findEmpresa(r, `regexp_replace(coalesce(whatsapp, ''), '\D', '', 'g') = $1`, digits)
	}
	return "", nil
}

// empresaDoPayload resolve o ID interno ou o nome fantasia recebido na reserva.
func (a *App) empresaDoPayload(r *http.Request, id, nome string) (string, error) {
	if id != "" {
		if !isUUID(id) {
			return "", sql.ErrNoRows
		}
		return a.findEmpresa(r, `id = $1::uuid`, id)
	}
	empresa, err := a.resolveEmpresa(r, nome)
	if errors.Is(err, sql.ErrNoRows) && telefoneAntigoPattern.MatchString(nome) {
		// Compatibilidade com formulários antigos que enviavam o telefone.
		return a.findEmpresa(r, `regexp_replace(coalesce(whatsapp, ''), '\D', '', 'g') = $1`, nome)
	}
	return empresa, err
}

func writeEmpresaError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "empresa não encontrada"})
	case errors.Is(err, errEmpresaAmbigua):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "nome fantasia vinculado a mais de uma empresa"})
	default:
		respondError(w, err)
	}
}
