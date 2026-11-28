package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/floxflix/floxflix/internal/utils"
	"github.com/go-chi/chi/v5"
)

// Pinger abstracts database connectivity checks for health/readiness endpoints.
type Pinger interface {
	Ping(ctx context.Context) error
}

func RegisterHealthRoutes(r chi.Router, db Pinger) {
	r.Get("/healthz", handleHealth(db))
	r.Get("/healthz/ping", handlePing())
	r.Get("/healthz/ready", handleReady(db))
}

func handleHealth(db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		status := "healthy"
		code := http.StatusOK
		if err := db.Ping(ctx); err != nil {
			status = "unhealthy"
			code = http.StatusServiceUnavailable
		}

		utils.JSON(w, code, map[string]any{
			"status":  status,
			"message": "FloxFlix API",
		})
	}
}

func handlePing() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		utils.JSON(w, http.StatusOK, map[string]string{
			"message": "pong",
		})
	}
}

func handleReady(db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		status := "ready"
		code := http.StatusOK
		if err := db.Ping(ctx); err != nil {
			status = "not ready"
			code = http.StatusServiceUnavailable
		}

		utils.JSON(w, code, map[string]any{
			"status":    status,
			"message":   "FloxFlix API",
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		})
	}
}
