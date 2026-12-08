package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/middleware"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/floxflix/floxflix/internal/utils"
	"github.com/go-chi/chi/v5"
)

func RegisterViewerRoutes(r chi.Router, viewers repository.ViewerRepository, tokens repository.TokenRepository, cfg *config.Config) {
	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(cfg.JWTSecret, tokens))
		r.With(middleware.RequirePrivilege("read", "viewer:read", "viewer:*")).Get("/v1/api/viewers", handleListViewers(viewers))
		r.With(middleware.RequirePrivilege("read", "viewer:read", "viewer:*")).Get("/v1/api/viewers/{uuid}", handleGetViewer(viewers))
		r.With(middleware.RequirePrivilege("write", "viewer:write", "viewer:*")).Post("/v1/api/viewers", handleCreateViewer(viewers))
		r.With(middleware.RequirePrivilege("update", "viewer:update", "viewer:*")).Put("/v1/api/viewers/{uuid}", handleUpdateViewer(viewers))
		r.With(middleware.RequirePrivilege("delete", "viewer:delete", "viewer:*")).Delete("/v1/api/viewers/{uuid}", handleDeleteViewer(viewers))
	})
}

func handleListViewers(viewersRepo repository.ViewerRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Unauthorized")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		viewers, err := viewersRepo.ListByUser(ctx, claims.UserUUID)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch viewers")
			return
		}

		responses := make([]models.ViewerResponse, len(viewers))
		for i := range viewers {
			responses[i] = viewers[i].ToResponse()
		}

		utils.Success(w, http.StatusOK, responses)
	}
}

func handleGetViewer(viewersRepo repository.ViewerRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Unauthorized")
			return
		}

		viewerUUID := chi.URLParam(r, "uuid")

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		viewer, err := viewersRepo.GetByIDAndUser(ctx, viewerUUID, claims.UserUUID)
		if err != nil {
			utils.Error(w, http.StatusNotFound, "Viewer not found")
			return
		}

		utils.Success(w, http.StatusOK, viewer.ToResponse())
	}
}

func handleCreateViewer(viewersRepo repository.ViewerRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Unauthorized")
			return
		}

		var req struct {
			Name   string `json:"name"`
			Color  string `json:"color"`
			Pin    string `json:"pin"`
			UsePin bool   `json:"use_pin"`
			Status string `json:"status"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Name == "" {
			utils.Error(w, http.StatusBadRequest, "Name is required")
			return
		}

		color := req.Color
		if color == "" {
			color = "#1890ff"
		}

		viewerID := repository.NewID()
		viewer := &models.Viewer{
			ID:        viewerID,
			UUID:      viewerID,
			Name:      req.Name,
			Color:     color,
			UsePin:    req.UsePin,
			Status:    req.Status,
			UserUUID:  claims.UserUUID,
			CreatedAt: time.Now().UTC(),
		}

		if req.UsePin && req.Pin != "" {
			hashed, err := utils.HashPassword(req.Pin)
			if err != nil {
				utils.Error(w, http.StatusInternalServerError, "Failed to hash pin")
				return
			}
			viewer.Pin = hashed
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := viewersRepo.Create(ctx, viewer); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to create viewer")
			return
		}

		utils.Success(w, http.StatusCreated, map[string]any{
			"status": "success",
			"id":     viewer.ID,
		})
	}
}

func handleUpdateViewer(viewersRepo repository.ViewerRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Unauthorized")
			return
		}

		viewerUUID := chi.URLParam(r, "uuid")

		var req struct {
			Name                  *string `json:"name"`
			Color                 *string `json:"color"`
			Pin                   *string `json:"pin"`
			UsePin                *bool   `json:"use_pin"`
			Status                *string `json:"status"`
			MaxMaturityRating     *string `json:"max_maturity_rating"`
			PreferredAudioLang    *string `json:"preferred_audio_lang"`
			PreferredSubtitleLang *string `json:"preferred_subtitle_lang"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		patch := repository.ViewerPatch{
			Name:                  req.Name,
			Color:                 req.Color,
			UsePin:                req.UsePin,
			Status:                req.Status,
			MaxMaturityRating:     req.MaxMaturityRating,
			PreferredAudioLang:    req.PreferredAudioLang,
			PreferredSubtitleLang: req.PreferredSubtitleLang,
		}
		if req.Pin != nil && *req.Pin != "" {
			hashed, err := utils.HashPassword(*req.Pin)
			if err != nil {
				utils.Error(w, http.StatusInternalServerError, "Failed to hash pin")
				return
			}
			patch.PinHash = &hashed
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := viewersRepo.Update(ctx, viewerUUID, claims.UserUUID, patch); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Viewer not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to update viewer")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
		})
	}
}

func handleDeleteViewer(viewersRepo repository.ViewerRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Unauthorized")
			return
		}

		viewerUUID := chi.URLParam(r, "uuid")

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := viewersRepo.Delete(ctx, viewerUUID, claims.UserUUID); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Viewer not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to delete viewer")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
		})
	}
}
