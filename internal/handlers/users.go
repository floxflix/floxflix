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

func RegisterUserRoutes(r chi.Router, users repository.UserRepository, tokens repository.TokenRepository, cfg *config.Config) {
	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(cfg.JWTSecret, tokens))
		r.With(middleware.RequirePrivilege("read", "user:read", "user:*")).Get("/v1/api/users", handleListUsers(users))
		r.With(middleware.RequirePrivilege("read", "user:read", "user:*")).Get("/v1/api/users/{id}", handleGetUser(users))
		r.With(middleware.RequirePrivilege("write", "user:write", "user:*")).Post("/v1/api/users", handleCreateUser(users))
		r.With(middleware.RequirePrivilege("update", "user:update", "user:*")).Put("/v1/api/users/{id}", handleUpdateUser(users))
		r.With(middleware.RequirePrivilege("delete", "user:delete", "user:*")).Delete("/v1/api/users/{id}", handleDeleteUser(users))
	})
}

func handleListUsers(usersRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		users, err := usersRepo.List(ctx)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch users")
			return
		}

		responses := make([]models.UserResponse, len(users))
		for i := range users {
			responses[i] = users[i].ToResponse()
		}

		utils.Success(w, http.StatusOK, responses)
	}
}

func handleGetUser(usersRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid user ID")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		user, err := usersRepo.GetByID(ctx, id)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "User not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch user")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"user":   user.ToResponse(),
		})
	}
}

func handleCreateUser(usersRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username   string   `json:"username"`
			Password   string   `json:"password"`
			Email      string   `json:"email"`
			Role       string   `json:"role"`
			Privileges []string `json:"privileges"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Username == "" || req.Password == "" || req.Email == "" {
			utils.Error(w, http.StatusBadRequest, "Username, password, and email are required")
			return
		}

		hashedPassword, err := utils.HashPassword(req.Password)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to hash password")
			return
		}

		privileges := req.Privileges
		if privileges == nil {
			privileges = []string{"read"}
		}

		userID := repository.NewID()
		now := time.Now().UTC()

		user := &models.User{
			ID:         userID,
			UUID:       userID,
			Username:   req.Username,
			Password:   hashedPassword,
			Email:      req.Email,
			Role:       req.Role,
			Privileges: privileges,
			CreatedAt:  now,
		}
		viewer := &models.Viewer{
			ID:        repository.NewID(),
			Name:      req.Username,
			Color:     "#1890ff",
			UsePin:    false,
			Status:    "active",
			UserUUID:  userID,
			CreatedAt: now,
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := usersRepo.CreateWithDefaultViewer(ctx, user, viewer); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, "Username or email already exists")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to create user")
			return
		}

		utils.Success(w, http.StatusCreated, map[string]any{
			"status": "success",
			"id":     user.ID,
		})
	}
}

func handleUpdateUser(usersRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid user ID")
			return
		}

		var req struct {
			Username   *string         `json:"username"`
			Email      *string         `json:"email"`
			Password   *string         `json:"password"`
			Avatar     *string         `json:"avatar"`
			Role       *string         `json:"role"`
			Privileges *[]string       `json:"privileges"`
			Profile    *models.Profile `json:"profile"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		patch := repository.UserPatch{
			Username: req.Username,
			Email:    req.Email,
			Avatar:   req.Avatar,
			Role:     req.Role,
		}
		if req.Password != nil && *req.Password != "" {
			hashed, err := utils.HashPassword(*req.Password)
			if err != nil {
				utils.Error(w, http.StatusInternalServerError, "Failed to hash password")
				return
			}
			patch.Password = &hashed
		}
		if req.Privileges != nil {
			patch.Privileges = *req.Privileges
			patch.HasPrivs = true
		}
		if req.Profile != nil {
			patch.Profile = req.Profile
			patch.HasProfile = true
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := usersRepo.Update(ctx, id, patch); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, "Username or email already exists")
				return
			}
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "User not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to update user")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"id":     id,
		})
	}
}

func handleDeleteUser(usersRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := uuid.Parse(id); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid user ID")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := usersRepo.Delete(ctx, id); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "User not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to delete user")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"id":     id,
		})
	}
}
