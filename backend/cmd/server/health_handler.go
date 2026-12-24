package main

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

func newAPIHealthHandler(pool *pgxpool.Pool, activeProvider, defaultModel string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"status":       "unhealthy",
				"database":     "disconnected",
				"llm_provider": activeProvider,
				"llm_model":    defaultModel,
				"error":        "database ping failed",
			})
			return
		}
		var userCount, buCount int64
		if err := pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM directory_users`).Scan(&userCount); err != nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"status":       "unhealthy",
				"database":     "error",
				"llm_provider": activeProvider,
				"llm_model":    defaultModel,
			})
			return
		}
		if err := pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM business_units_projection`).Scan(&buCount); err != nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"status":       "unhealthy",
				"database":     "error",
				"llm_provider": activeProvider,
				"llm_model":    defaultModel,
			})
			return
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{
			"status":                "ok",
			"database":              "connected",
			"seeded_users":          userCount,
			"seeded_business_units": buCount,
			"llm_provider":          activeProvider,
			"llm_model":             defaultModel,
		})
	}
}

func writeJSONStatus(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
