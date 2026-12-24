package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	_ "github.com/lib/pq"
)

func main() {
	loadEnvFile(filepath.Join(filepath.Dir(mustExePath()), ".env"))
	// Também permite iniciar com "go run ." dentro da pasta server.
	loadEnvFile(".env")

	cfg := ConfigFromEnv()

	// O site funciona sem banco: a API fica indisponível (503) e o
	// frontend usa os dados de exemplo embutidos.
	// Conexão com banco é feita em background para não bloquear startup.
	// Criado antes da goroutine para que a conexão, quando estabelecida,
	// seja publicada no App (e não perdida numa cópia de valor nil).
	app := &App{googleReviews: googleBusinessClientFromEnv(), googlePlaces: googlePlacesClientFromEnv()}

	go func() {
		conn, err := sql.Open("postgres", cfg.DSN())
		if err != nil {
			log.Printf("AVISO: erro ao configurar conexão com banco: %v", err)
			return
		}

		conn.SetMaxOpenConns(16)
		conn.SetMaxIdleConns(8)
		conn.SetConnMaxIdleTime(5 * time.Minute)
		conn.SetConnMaxLifetime(30 * time.Minute)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := conn.PingContext(ctx); err != nil {
			log.Printf("AVISO: banco indisponível (%v) — a API de imóveis ficará fora do ar e o site usará os dados de exemplo", err)
			conn.Close()
			return
		}

		// O catálogo fica disponível assim que o banco responde. As tabelas
		// auxiliares são preparadas em seguida, sem atrasar a página inicial.
		app.db.Store(conn)
		log.Printf("conectado ao banco %s@%s:%s/%s", cfg.DBUser, cfg.DBHost, cfg.DBPort, cfg.DBName)

		if err := ensureLocalPOITable(context.Background(), conn); err != nil {
			log.Printf("AVISO: não foi possível preparar catálogo local OSM: %v", err)
		} else {
			go runLocalPOISync(conn)
		}
		if app.googlePlaces != nil && app.googlePlaces.key != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := ensureGooglePlacesUsageTable(ctx, conn); err != nil {
				log.Print("AVISO: não foi possível preparar o controle de uso do Google Places")
			}
			cancel()
		}
		if _, err := conn.ExecContext(context.Background(), `
			CREATE TABLE IF NOT EXISTS avaliacoes (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				imovel_id UUID NOT NULL REFERENCES imoveis(id) ON DELETE CASCADE,
				nome VARCHAR(100) NOT NULL,
				nota SMALLINT NOT NULL CHECK (nota BETWEEN 1 AND 5),
				comentario TEXT,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			);
			CREATE INDEX IF NOT EXISTS idx_avaliacoes_imovel ON avaliacoes(imovel_id);
		`); err != nil {
			log.Printf("AVISO: não foi possível criar tabela avaliacoes: %v", err)
		}
		if _, err := conn.ExecContext(context.Background(), `
			CREATE TABLE IF NOT EXISTS avaliacoes_empresas (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				empresa_id UUID NOT NULL REFERENCES empresas(id) ON DELETE CASCADE,
				nome VARCHAR(100) NOT NULL,
				nota SMALLINT NOT NULL CHECK (nota BETWEEN 1 AND 5),
				comentario TEXT,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			);
			CREATE INDEX IF NOT EXISTS idx_avaliacoes_empresas_empresa ON avaliacoes_empresas(empresa_id, created_at DESC);
		`); err != nil {
			log.Printf("AVISO: não foi possível criar tabela avaliacoes_empresas: %v", err)
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/imoveis", app.listImoveis)
	mux.HandleFunc("GET /api/imoveis/links", app.listImovelLinks)
	mux.HandleFunc("GET /api/imoveis/{id}", app.getImovel)
	mux.HandleFunc("GET /api/imoveis/{id}/disponibilidade", app.getAvailability)
	mux.HandleFunc("GET /api/imoveis/{id}/cotacao", app.getStayQuote)
	mux.HandleFunc("GET /api/imoveis/{id}/mapa", app.redirectImovelToGoogleMaps)
	mux.HandleFunc("GET /api/imoveis/{id}/mapa-embed", app.getImovelMapEmbed)
	mux.HandleFunc("GET /api/empresa", app.getEmpresa)
	mux.HandleFunc("GET /api/pontos-interesse", app.listPontosInteresse)
	mux.HandleFunc("GET /api/imoveis/{id}/pontos-proximos", app.listNearbyPlaces)
	mux.HandleFunc("GET /api/status", app.getStatus)
	mux.HandleFunc("GET /api/imoveis/{id}/avaliacoes", app.listAvaliacoes)
	mux.HandleFunc("GET /api/imoveis/{id}/avaliacoes-google", app.listGoogleAvaliacoes)
	mux.HandleFunc("POST /api/imoveis/{id}/avaliacoes", app.createAvaliacao)
	mux.HandleFunc("GET /api/empresas/{id}/avaliacoes", app.listEmpresaAvaliacoes)
	mux.HandleFunc("POST /api/empresas/{id}/avaliacoes", app.createEmpresaAvaliacao)
	mux.HandleFunc("GET /api/empresas/{id}/avaliacoes-google", app.listEmpresaGoogleAvaliacoes)
	mux.HandleFunc("GET /api/clientes/lookup", app.lookupCliente)
	mux.HandleFunc("POST /api/clientes", app.createCliente)
	mux.HandleFunc("POST /api/reservas", app.createReserva)
	mux.HandleFunc("POST /api/reservas/cancelar", app.cancelReserva)
	mux.HandleFunc("GET /debug/pontos", app.debugPontos)
	mux.Handle("/", staticHandler(cfg.SiteDir))

	addr := ":" + cfg.Port
	log.Printf("servidor em http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, compressAPI(mux)))
}

func mustExePath() string {
	if exe, err := os.Executable(); err == nil {
		if abs, err := filepath.Abs(exe); err == nil {
			return abs
		}
	}
	return "."
}
