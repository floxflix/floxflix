package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/middleware"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/go-chi/chi/v5"
)

func TestSettingsFFmpegEndpoints(t *testing.T) {
	ctx := context.Background()
	db, err := database.OpenSQLite(ctx, filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatalf("database.OpenSQLite: %v", err)
	}
	defer db.Close()

	repos := repository.New(db)
	cfg := &config.Config{
		JWTSecret:      []byte("0123456789abcdef0123456789abcdef"),
		HLSSegmentTime: 10,
		HLSSegmentType: "fmp4",
		HLSListSize:    0,
	}

	r := chi.NewRouter()
	RegisterSettingsRoutes(r, repos.Settings, repos.Tokens, cfg)

	adminID := repository.NewID()
	if err := repos.Users.CreateWithDefaultViewer(ctx, &models.User{
		ID:         adminID,
		UUID:       adminID,
		Username:   "admin_settings",
		Email:      "admin_settings@example.com",
		Password:   "pw",
		Role:       "admin",
		Privileges: []string{"*"},
	}, nil); err != nil {
		t.Fatalf("create admin: %v", err)
	}

	adminTok, _ := middleware.GenerateAccessToken(cfg.JWTSecret, adminID, "admin", adminID, []string{"*"}, time.Hour)
	userTok, _ := middleware.GenerateAccessToken(cfg.JWTSecret, repository.NewID(), "user", repository.NewID(), []string{"read"}, time.Hour)
	readerTok, _ := middleware.GenerateAccessToken(cfg.JWTSecret, repository.NewID(), "user", repository.NewID(), []string{"settings:read"}, time.Hour)

	// 1. Unauthenticated -> 401
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/api/settings/ffmpeg", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET = %d, want 401", rec.Code)
	}

	// 2. Regular user -> 403
	req := httptest.NewRequest(http.MethodGet, "/v1/api/settings/ffmpeg", nil)
	req.Header.Set("Authorization", "Bearer "+userTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("regular user GET = %d, want 403", rec.Code)
	}

	// 3. settings:read user -> 200 GET, 403 PUT
	req = httptest.NewRequest(http.MethodGet, "/v1/api/settings/ffmpeg", nil)
	req.Header.Set("Authorization", "Bearer "+readerTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings:read GET = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPut, "/v1/api/settings/ffmpeg", bytes.NewBufferString(`{"video_copy":{"mode":"balanced"}}`))
	req.Header.Set("Authorization", "Bearer "+readerTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("settings:read PUT = %d, want 403", rec.Code)
	}

	// 4. Admin GET returns default strict config + presets + preview
	req = httptest.NewRequest(http.MethodGet, "/v1/api/settings/ffmpeg", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin GET = %d, want 200", rec.Code)
	}
	var getResp struct {
		Config  models.FFmpegConfig          `json:"config"`
		Source  string                       `json:"source"`
		Presets []models.VideoCopyPresetInfo `json:"presets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("unmarshal GET: %v", err)
	}
	if getResp.Source != "default" || getResp.Config.VideoCopy.Mode != models.VideoCopyModeStrict || len(getResp.Presets) != 5 {
		t.Fatalf("unexpected GET response: source=%q mode=%q presets=%d", getResp.Source, getResp.Config.VideoCopy.Mode, len(getResp.Presets))
	}

	// 5. Preview validates and returns command without saving
	previewPayload := `{"video_copy":{"mode":"permissive"},"video_encode":{"crf":20,"preset":"fast"},"adaptive_streaming":{"enabled":true},"pipeline":{"keep_source":true}}`
	req = httptest.NewRequest(http.MethodPost, "/v1/api/settings/ffmpeg/preview", bytes.NewBufferString(previewPayload))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST preview = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "-crf 20") || !strings.Contains(rec.Body.String(), "keep_source=true") {
		t.Fatalf("unexpected preview body: %s", rec.Body.String())
	}

	// 6. Invalid PUT rejected with 400
	req = httptest.NewRequest(http.MethodPut, "/v1/api/settings/ffmpeg", bytes.NewBufferString(`{"video_encode":{"crf":99}}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid PUT = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}

	// 7. Valid PUT persists to DB
	updatePayload := `{
		"video_copy": {"mode": "balanced"},
		"audio_copy": {"mode": "copy_compatible", "allowed_codecs": ["aac"], "max_channels": 2},
		"video_encode": {"preset": "fast", "crf": 21, "maxrate": "5M", "bufsize": "10M"},
		"adaptive_streaming": {"enabled": true, "never_upscale": true},
		"hls": {"segment_time": 6, "segment_type": "fmp4", "playlist_type": "vod"},
		"pipeline": {"keep_source": true}
	}`
	req = httptest.NewRequest(http.MethodPut, "/v1/api/settings/ffmpeg", bytes.NewBufferString(updatePayload))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// Subsequent GET reflects persisted config
	req = httptest.NewRequest(http.MethodGet, "/v1/api/settings/ffmpeg", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var afterPut struct {
		Config    models.FFmpegConfig `json:"config"`
		Source    string              `json:"source"`
		UpdatedBy string              `json:"updated_by"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &afterPut)
	if afterPut.Source != "database" || afterPut.UpdatedBy != adminID ||
		afterPut.Config.VideoCopy.Mode != models.VideoCopyModeBalanced ||
		afterPut.Config.VideoCopy.RequireX264Header ||
		afterPut.Config.HLS.SegmentTime != 6 ||
		!afterPut.Config.AdaptiveStreaming.Enabled ||
		!afterPut.Config.Pipeline.KeepSource {
		t.Fatalf("unexpected GET after PUT: %+v", afterPut)
	}

	// 8. Reset deletes override and returns defaults
	req = httptest.NewRequest(http.MethodPost, "/v1/api/settings/ffmpeg/reset", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST reset = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/api/settings/ffmpeg", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var afterReset struct {
		Config models.FFmpegConfig `json:"config"`
		Source string              `json:"source"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &afterReset)
	if afterReset.Source != "default" || afterReset.Config.VideoCopy.Mode != models.VideoCopyModeStrict || afterReset.Config.AdaptiveStreaming.Enabled {
		t.Fatalf("unexpected GET after reset: %+v", afterReset)
	}
}
