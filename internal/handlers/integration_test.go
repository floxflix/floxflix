package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/queue"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/go-chi/chi/v5"
)

func TestAPI_EndToEndSQLite(t *testing.T) {
	db, err := database.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("database.OpenSQLite: %v", err)
	}
	defer db.Close()

	repos := repository.New(db)

	cfg := &config.Config{
		JWTSecret:       []byte("0123456789abcdef0123456789abcdef"),
		UploadFolder:    t.TempDir(),
		AccessTokenTTL:  time.Hour,
		RefreshTokenTTL: 24 * time.Hour,
		CookieSecure:    false,
		CookieSameSite:  http.SameSiteLaxMode,
	}
	q := queue.New(
		repos.Catalog,
		cfg,
		queue.WithJobRepository(repos.ConversionJobs),
		queue.WithSettingsRepository(repos.Settings),
	)

	r := chi.NewRouter()
	RegisterHealthRoutes(r, db)
	RegisterAuthRoutes(r, repos.Users, repos.Tokens, cfg)
	RegisterUserRoutes(r, repos.Users, repos.Tokens, cfg)
	RegisterViewerRoutes(r, repos.Viewers, repos.Tokens, cfg)
	RegisterVideoRoutes(r, repos.Catalog, repos.Tokens, cfg, q)
	RegisterGenresRoutes(r, repos.Genres, repos.Tokens, cfg)
	RegisterCastRoutes(r, repos.Cast, repos.Tokens, cfg)
	RegisterSettingsRoutes(r, repos.Settings, repos.Tokens, cfg)

	// 1. Readiness probe
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz/ready", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz/ready = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// 2. Register admin user (creates default viewer atomically)
	regBody := `{"username":"elvis","password":"strongpassword","email":"elvis@example.com","role":"admin"}`
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/api/auth/register", bytes.NewBufferString(regBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /register = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}

	// 3. Login and grab bearer token
	loginBody := `{"username":"elvis","password":"strongpassword"}`
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/api/auth/login", bytes.NewBufferString(loginBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /login = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginResp); err != nil || loginResp.AccessToken == "" {
		t.Fatalf("missing access_token in login response: %s", rec.Body.String())
	}

	// 4. List viewers (should contain the default viewer)
	req := httptest.NewRequest(http.MethodGet, "/v1/api/viewers", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /viewers = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	var viewers []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &viewers); err != nil || len(viewers) != 1 {
		t.Fatalf("expected 1 default viewer, got %s", rec.Body.String())
	}

	// 5. Create & fetch catalog TV show + add episode
	showBody := `{"title":"Andor","type":"tvshow","genre":["Sci-Fi"],"seasons":[{"season_number":1,"episodes":[{"episode_number":1,"title":"Kassa"}]}]}`
	req = httptest.NewRequest(http.MethodPost, "/v1/api/videos", bytes.NewBufferString(showBody))
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /videos = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	req = httptest.NewRequest(http.MethodGet, "/v1/api/videos/"+created.ID+"/details", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /videos/{id}/details = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// 6. Logout blacklists token -> subsequent auth check returns 401
	req = httptest.NewRequest(http.MethodDelete, "/v1/api/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /logout = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/api/auth/check", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /auth/check after logout = %d, want 401", rec.Code)
	}
}
