package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/middleware"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/queue"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/floxflix/floxflix/internal/utils"
	"github.com/go-chi/chi/v5"
)

func RegisterSettingsRoutes(r chi.Router, settings repository.SettingsRepository, tokens repository.TokenRepository, cfg *config.Config) {
	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(cfg.JWTSecret, tokens))

		r.With(requireSettingsAccess(false)).Get("/v1/api/settings/ffmpeg", handleGetFFmpegSettings(settings, cfg))
		r.With(requireSettingsAccess(true)).Put("/v1/api/settings/ffmpeg", handleUpdateFFmpegSettings(settings, cfg))
		r.With(requireSettingsAccess(true)).Post("/v1/api/settings/ffmpeg/reset", handleResetFFmpegSettings(settings, cfg))
		r.With(requireSettingsAccess(false)).Post("/v1/api/settings/ffmpeg/preview", handlePreviewFFmpegSettings(cfg))
	})
}

func requireSettingsAccess(write bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.GetClaims(r)
			if claims == nil {
				utils.Error(w, http.StatusUnauthorized, "Authentication required")
				return
			}
			if hasSettingsAccess(claims, write) {
				next.ServeHTTP(w, r)
				return
			}
			utils.Error(w, http.StatusForbidden, "Admin or settings management privilege required")
		})
	}
}

func hasSettingsAccess(claims *middleware.TokenClaims, write bool) bool {
	if strings.EqualFold(claims.Role, "admin") {
		return true
	}
	if slices.Contains(claims.Privileges, "*") ||
		slices.Contains(claims.Privileges, "manage") ||
		slices.Contains(claims.Privileges, "settings:*") ||
		slices.Contains(claims.Privileges, "settings:manage") {
		return true
	}
	if !write && slices.Contains(claims.Privileges, "settings:read") {
		return true
	}
	return false
}

func handleGetFFmpegSettings(settings repository.SettingsRepository, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		ffCfg, source, row := queue.ResolveFFmpegConfig(ctx, settings, cfg)

		resp := map[string]any{
			"config":  ffCfg,
			"source":  source,
			"presets": models.VideoCopyPresets(ffCfg.HLS.SegmentType),
			"preview": queue.PreviewFFmpegCommands(ffCfg),
		}
		if row != nil {
			resp["updated_at"] = row.UpdatedAt
			if row.UpdatedBy != "" {
				resp["updated_by"] = row.UpdatedBy
			}
		}

		utils.Success(w, http.StatusOK, resp)
	}
}

func handleUpdateFFmpegSettings(settings repository.SettingsRepository, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ffCfg := models.DefaultFFmpegConfig(cfg.HLSSegmentTime, cfg.HLSSegmentType, cfg.HLSListSize)
		if err := utils.DecodeBody(r, &ffCfg); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		ffCfg.Normalize()
		if err := ffCfg.Validate(); err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}

		raw, err := json.Marshal(ffCfg)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to serialize FFmpeg configuration")
			return
		}

		var updatedBy string
		if claims := middleware.GetClaims(r); claims != nil {
			updatedBy = claims.UserID
		}

		setting := &models.AppSetting{
			Key:       models.SettingKeyFFmpegConfig,
			Value:     raw,
			UpdatedBy: updatedBy,
			UpdatedAt: time.Now().UTC(),
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := settings.Upsert(ctx, setting); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to save FFmpeg configuration")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status":     "success",
			"config":     ffCfg,
			"source":     "database",
			"updated_at": setting.UpdatedAt,
			"updated_by": setting.UpdatedBy,
			"presets":    models.VideoCopyPresets(ffCfg.HLS.SegmentType),
			"preview":    queue.PreviewFFmpegCommands(ffCfg),
		})
	}
}

func handleResetFFmpegSettings(settings repository.SettingsRepository, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := settings.Delete(ctx, models.SettingKeyFFmpegConfig); err != nil && !errors.Is(err, repository.ErrNotFound) {
			utils.Error(w, http.StatusInternalServerError, "Failed to reset FFmpeg configuration")
			return
		}

		ffCfg := models.DefaultFFmpegConfig(cfg.HLSSegmentTime, cfg.HLSSegmentType, cfg.HLSListSize)
		utils.Success(w, http.StatusOK, map[string]any{
			"status":  "success",
			"config":  ffCfg,
			"source":  "default",
			"presets": models.VideoCopyPresets(ffCfg.HLS.SegmentType),
			"preview": queue.PreviewFFmpegCommands(ffCfg),
		})
	}
}

func handlePreviewFFmpegSettings(cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ffCfg := models.DefaultFFmpegConfig(cfg.HLSSegmentTime, cfg.HLSSegmentType, cfg.HLSListSize)
		if err := utils.DecodeBody(r, &ffCfg); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		ffCfg.Normalize()
		if err := ffCfg.Validate(); err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"config":  ffCfg,
			"preview": queue.PreviewFFmpegCommands(ffCfg),
		})
	}
}
