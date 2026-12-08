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
	"github.com/google/uuid"
)

func RegisterCastRoutes(r chi.Router, cast repository.CastRepository, tokens repository.TokenRepository, cfg *config.Config) {
	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(cfg.JWTSecret, tokens))
		r.With(middleware.RequirePrivilege("read", "cast:read", "cast:*")).Get("/v1/api/cast", handleListCast(cast))
		r.With(middleware.RequirePrivilege("read", "cast:read", "cast:*")).Get("/v1/api/cast/{id}", handleGetCast(cast))
		r.With(middleware.RequirePrivilege("write", "cast:write", "cast:*")).Post("/v1/api/cast", handleCreateCast(cast))
		r.With(middleware.RequirePrivilege("update", "cast:update", "cast:*")).Put("/v1/api/cast/{id}", handleUpdateCast(cast))
		r.With(middleware.RequirePrivilege("delete", "cast:delete", "cast:*")).Delete("/v1/api/cast/{id}", handleDeleteCast(cast))
	})
}

func handleListCast(castRepo repository.CastRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		cast, err := castRepo.List(ctx)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch cast")
			return
		}

		utils.Success(w, http.StatusOK, cast)
	}
}

func handleGetCast(castRepo repository.CastRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid cast ID")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		member, err := castRepo.GetByID(ctx, id)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Cast not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch cast")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"genre":  member.ToResponse(),
		})
	}
}

func handleCreateCast(castRepo repository.CastRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name        string `json:"name"`
			BirthDate   string `json:"birth_date"`
			Nationality string `json:"nationality"`
			Gender      string `json:"gender"`
		}

		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Name == "" {
			utils.Error(w, http.StatusBadRequest, "Name is required")
			return
		}

		if req.BirthDate == "" {
			utils.Error(w, http.StatusBadRequest, "BirthDate is required")
			return
		}

		if req.Nationality == "" {
			utils.Error(w, http.StatusBadRequest, "Nationality is required")
			return
		}

		if req.Gender == "" {
			utils.Error(w, http.StatusBadRequest, "Gender is required")
			return
		}

		castID := repository.NewID()
		now := time.Now().UTC()

		member := &models.Cast{
			ID:          castID,
			UUID:        castID,
			Name:        req.Name,
			BirthDate:   req.BirthDate,
			Nationality: req.Nationality,
			Gender:      req.Gender,
			CreatedAt:   now,
			UpdatedAt:   now,
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := castRepo.Create(ctx, member); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, "Cast already exists")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to create cast")
			return
		}

		utils.Success(w, http.StatusCreated, map[string]any{
			"status": "success",
			"id":     member.ID,
		})
	}
}

func handleUpdateCast(castRepo repository.CastRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid cast ID")
			return
		}

		var req struct {
			Name        *string `json:"name"`
			BirthDate   *string `json:"birth_date"`
			Nationality *string `json:"nationality"`
			Gender      *string `json:"gender"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		patch := repository.CastPatch{
			Name:        req.Name,
			BirthDate:   req.BirthDate,
			Nationality: req.Nationality,
			Gender:      req.Gender,
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := castRepo.Update(ctx, id, patch); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, "Cast already exists")
				return
			}
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Cast not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to update cast")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"id":     id,
		})
	}
}

func handleDeleteCast(castRepo repository.CastRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid cast ID")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := castRepo.Delete(ctx, id); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Cast not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to delete cast")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"id":     id,
		})
	}
}
