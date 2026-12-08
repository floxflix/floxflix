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

func RegisterGenresRoutes(r chi.Router, genres repository.GenreRepository, tokens repository.TokenRepository, cfg *config.Config) {
	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(cfg.JWTSecret, tokens))
		r.With(middleware.RequirePrivilege("read", "genres:read", "genres:*")).Get("/v1/api/genres", handleListGenres(genres))
		r.With(middleware.RequirePrivilege("read", "genres:read", "genres:*")).Get("/v1/api/genres/{id}", handleGetGenre(genres))
		r.With(middleware.RequirePrivilege("write", "genres:write", "genres:*")).Post("/v1/api/genres", handleCreateGenre(genres))
		r.With(middleware.RequirePrivilege("update", "genres:update", "genres:*")).Put("/v1/api/genres/{id}", handleUpdateGenre(genres))
		r.With(middleware.RequirePrivilege("delete", "genres:delete", "genres:*")).Delete("/v1/api/genres/{id}", handleDeleteGenre(genres))
	})
	r.Get("/v1/api/bot/genres", handleListGenres(genres))
}

func handleListGenres(genresRepo repository.GenreRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		genres, err := genresRepo.List(ctx)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch genres")
			return
		}

		utils.Success(w, http.StatusOK, genres)
	}
}

func handleGetGenre(genresRepo repository.GenreRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid genre ID")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		genre, err := genresRepo.GetByID(ctx, id)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Genre not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch genre")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"genre":  genre.ToResponse(),
		})
	}
}

func handleCreateGenre(genresRepo repository.GenreRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Genre string `json:"genre"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Genre == "" {
			utils.Error(w, http.StatusBadRequest, "Genre is required")
			return
		}

		genreID := repository.NewID()
		now := time.Now().UTC()

		genre := &models.Genre{
			ID:        genreID,
			UUID:      genreID,
			Genre:     req.Genre,
			CreatedAt: now,
			UpdatedAt: now,
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := genresRepo.Create(ctx, genre); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, "Genre already exists")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to create genre")
			return
		}

		utils.Success(w, http.StatusCreated, map[string]any{
			"status": "success",
			"id":     genre.ID,
		})
	}
}

func handleUpdateGenre(genresRepo repository.GenreRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid genre ID")
			return
		}

		var req struct {
			Genre string `json:"genre"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		if req.Genre == "" {
			utils.Error(w, http.StatusBadRequest, "Genre is required")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := genresRepo.Update(ctx, id, req.Genre); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, "Genre already exists")
				return
			}
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Genre not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to update genre")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"id":     id,
		})
	}
}

func handleDeleteGenre(genresRepo repository.GenreRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid genre ID")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := genresRepo.Delete(ctx, id); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Genre not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to delete genre")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"id":     id,
		})
	}
}
