package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type empresaTestConnector struct {
	query func(string, []driver.NamedValue) ([][]driver.Value, error)
}

func (c empresaTestConnector) Connect(context.Context) (driver.Conn, error) {
	return &empresaTestConn{query: c.query}, nil
}
func (c empresaTestConnector) Driver() driver.Driver { return empresaTestDriver{} }

type empresaTestDriver struct{}

func (empresaTestDriver) Open(string) (driver.Conn, error) { return nil, errors.New("unsupported") }

type empresaTestConn struct {
	query func(string, []driver.NamedValue) ([][]driver.Value, error)
}

func (*empresaTestConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (*empresaTestConn) Close() error                        { return nil }
func (*empresaTestConn) Begin() (driver.Tx, error)           { return nil, errors.New("unsupported") }
func (c *empresaTestConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.query(query, args)
	if err != nil {
		return nil, err
	}
	return &empresaTestRows{rows: rows}, nil
}

type empresaTestRows struct {
	rows [][]driver.Value
	pos  int
}

func (r *empresaTestRows) Columns() []string {
	if len(r.rows) == 0 {
		return []string{"id"}
	}
	return make([]string, len(r.rows[0]))
}
func (*empresaTestRows) Close() error { return nil }
func (r *empresaTestRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.pos])
	r.pos++
	return nil
}

func empresaTestApp(t *testing.T, query func(string, []driver.NamedValue) ([][]driver.Value, error)) *App {
	t.Helper()
	db := sql.OpenDB(empresaTestConnector{query: query})
	t.Cleanup(func() { _ = db.Close() })
	app := &App{}
	app.db.Store(db)
	return app
}

func TestResolveEmpresaNomeFantasia(t *testing.T) {
	var calls []string
	app := empresaTestApp(t, func(query string, args []driver.NamedValue) ([][]driver.Value, error) {
		if len(args) != 1 {
			t.Fatalf("argumentos inesperados: %v", args)
		}
		value := args[0].Value.(string)
		calls = append(calls, value)
		switch {
		case strings.Contains(query, "lower(btrim(nome_fantasia)) ="):
			if value == "Pousada São José" {
				return [][]driver.Value{{"empresa-1"}}, nil
			}
		case strings.Contains(query, "regexp_replace(translate("):
			if value == "pousadasaojose" {
				return [][]driver.Value{{"empresa-1"}}, nil
			}
		default:
			t.Fatalf("consulta inesperada: %s", query)
		}
		return nil, nil
	})
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, name := range []string{"  Pousada São José  ", "pousada-sao-jose"} {
		id, err := app.resolveEmpresa(r, name)
		if err != nil || id != "empresa-1" {
			t.Fatalf("nome %q: %q, %v", name, id, err)
		}
	}
	id, err := app.resolveEmpresa(r, "pousadasaojose")
	if err != nil || id != "empresa-1" || calls[len(calls)-1] != "pousadasaojose" {
		t.Fatalf("slug: %q, %v, chamadas %v", id, err, calls)
	}
}

func TestEmpresaAmbiguaOuInexistenteNaoRetornaCatalogoGeral(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows [][]driver.Value
		want int
	}{
		{"inexistente", nil, http.StatusNotFound},
		{"duplicada", [][]driver.Value{{"1"}, {"2"}}, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := empresaTestApp(t, func(query string, _ []driver.NamedValue) ([][]driver.Value, error) {
				if !strings.Contains(query, "FROM empresas") {
					t.Fatalf("consulta fora do vínculo: %s", query)
				}
				return tc.rows, nil
			})
			r := httptest.NewRequest(http.MethodGet, "/api/imoveis?"+url.Values{"nome_fantasia": {"Empresa"}}.Encode(), nil)
			w := httptest.NewRecorder()
			app.listImoveis(w, r)
			if w.Code != tc.want {
				t.Fatalf("status %d, esperado %d", w.Code, tc.want)
			}
		})
	}
}

func TestGetEmpresaRetornaNomeFantasia(t *testing.T) {
	app := empresaTestApp(t, func(query string, _ []driver.NamedValue) ([][]driver.Value, error) {
		if strings.Contains(query, "SELECT id::text") {
			return [][]driver.Value{{"11111111-1111-1111-1111-111111111111"}}, nil
		}
		return [][]driver.Value{{"11111111-1111-1111-1111-111111111111", "Pousada São José", "Razão", "12999999999", "Pousada São José", "", "", "", "", ""}}, nil
	})
	w := httptest.NewRecorder()
	app.getEmpresa(w, httptest.NewRequest(http.MethodGet, "/api/empresa?"+url.Values{"nome_fantasia": {"Pousada São José"}}.Encode(), nil))
	var result EmpresaDTO
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK || result.NomeFantasia != "Pousada São José" {
		t.Fatalf("resposta %d: %s (%v)", w.Code, w.Body.String(), err)
	}
}
