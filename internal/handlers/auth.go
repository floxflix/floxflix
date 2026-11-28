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

func RegisterAuthRoutes(r chi.Router, users repository.UserRepository, tokens repository.TokenRepository, cfg *config.Config) {
	r.Post("/v1/api/auth/login", handleLogin(users, cfg))
	r.Post("/v1/api/auth/register", handleRegister(users))

	r.With(middleware.JWTRefresh(cfg.JWTSecret, tokens)).
		Post("/v1/api/auth/token/refresh", handleRefreshToken(users, cfg))

	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(cfg.JWTSecret, tokens))
		r.Delete("/v1/api/auth/logout", handleLogout(tokens, cfg))
		r.Get("/v1/api/auth/check", handleAuthCheck(users))
	})
}

func handleLogin(users repository.UserRepository, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Username == "" || req.Password == "" {
			utils.Error(w, http.StatusBadRequest, "Username and password are required")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		user, err := users.GetByUsername(ctx, req.Username)
		if err != nil {
			utils.Error(w, http.StatusUnauthorized, "Invalid username or password")
			return
		}

		if !utils.VerifyPassword(user.Password, req.Password) {
			utils.Error(w, http.StatusUnauthorized, "Invalid username or password")
			return
		}

		accessToken, err := middleware.GenerateAccessToken(
			cfg.JWTSecret, user.ID, user.Role, user.UUID, user.Privileges, cfg.AccessTokenTTL,
		)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to generate access token")
			return
		}

		refreshToken, err := middleware.GenerateRefreshToken(
			cfg.JWTSecret, user.ID, user.UUID, cfg.RefreshTokenTTL,
		)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to generate refresh token")
			return
		}

		setAuthCookies(w, cfg, accessToken, refreshToken)

		utils.Success(w, http.StatusOK, map[string]any{
			"status":        "success",
			"access_token":  accessToken,
			"refresh_token": refreshToken,
			"username":      user.Username,
			"role":          user.Role,
		})
	}
}

func handleRegister(users repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Email    string `json:"email"`
			Role     string `json:"role"`
		}
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Username == "" || req.Password == "" || req.Email == "" {
			utils.Error(w, http.StatusBadRequest, "Username, password, and email are required")
			return
		}

		if len(req.Password) < 8 {
			utils.Error(w, http.StatusBadRequest, "Password must be at least 8 characters")
			return
		}

		hashedPassword, err := utils.HashPassword(req.Password)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to hash password")
			return
		}

		userID := repository.NewID()
		now := time.Now().UTC()

		role := req.Role
		if role == "" {
			role = "user"
		}

		user := &models.User{
			ID:         userID,
			UUID:       userID,
			Username:   req.Username,
			Password:   hashedPassword,
			Email:      req.Email,
			Role:       role,
			Privileges: []string{"read"},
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

		exists, err := users.ExistsByUsernameOrEmail(ctx, req.Username, req.Email)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to check existing user")
			return
		}
		if exists {
			utils.Error(w, http.StatusConflict, "Username or email already exists")
			return
		}

		if err := users.CreateWithDefaultViewer(ctx, user, viewer); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, "Username or email already exists")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to create user")
			return
		}

		utils.Success(w, http.StatusCreated, map[string]any{
			"status":  "success",
			"message": "User registered successfully",
		})
	}
}

func handleRefreshToken(users repository.UserRepository, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		user, err := users.GetByID(ctx, claims.UserID)
		if err != nil {
			utils.Error(w, http.StatusUnauthorized, "User not found")
			return
		}

		accessToken, err := middleware.GenerateAccessToken(
			cfg.JWTSecret, user.ID, user.Role, user.UUID, user.Privileges, cfg.AccessTokenTTL,
		)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to generate token")
			return
		}

		refreshToken, err := middleware.GenerateRefreshToken(
			cfg.JWTSecret, user.ID, user.UUID, cfg.RefreshTokenTTL,
		)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to generate refresh token")
			return
		}

		setAuthCookies(w, cfg, accessToken, refreshToken)

		utils.Success(w, http.StatusOK, map[string]any{
			"status":        "success",
			"access_token":  accessToken,
			"refresh_token": refreshToken,
		})
	}
}

func handleLogout(tokens repository.TokenRepository, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		_ = tokens.Blacklist(ctx, models.BlacklistedToken{
			JTI:       claims.ID,
			CreatedAt: time.Now().UTC(),
			ExpiresAt: claims.ExpiresAt.Time.UTC(),
		})

		http.SetCookie(w, newAuthCookie(cfg, "access_token", "", -1))
		http.SetCookie(w, newAuthCookie(cfg, "refresh_token", "", -1))

		utils.Success(w, http.StatusOK, map[string]any{
			"status":  "success",
			"message": "Logged out successfully",
		})
	}
}

func handleAuthCheck(users repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r)
		if claims == nil {
			utils.Error(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		user, err := users.GetByID(ctx, claims.UserID)
		if err != nil {
			utils.Error(w, http.StatusNotFound, "User not found")
			return
		}

		utils.Success(w, http.StatusOK, map[string]any{
			"status":        "success",
			"authenticated": true,
			"user":          user.ToResponse(),
		})
	}
}

// setAuthCookies writes the access and refresh cookies with their configured
// lifetimes. Login and refresh share it so a rotated session always ends up
// with both cookies in the same shape.
func setAuthCookies(w http.ResponseWriter, cfg *config.Config, accessToken, refreshToken string) {
	http.SetCookie(w, newAuthCookie(cfg, "access_token", accessToken, int(cfg.AccessTokenTTL.Seconds())))
	http.SetCookie(w, newAuthCookie(cfg, "refresh_token", refreshToken, int(cfg.RefreshTokenTTL.Seconds())))
}

func newAuthCookie(cfg *config.Config, name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   cfg.CookieSecure,
		SameSite: cfg.CookieSameSite,
		MaxAge:   maxAge,
	}
}
