package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/handlers"
	"github.com/floxflix/floxflix/internal/middleware"
	"github.com/floxflix/floxflix/internal/queue"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/floxflix/floxflix/internal/web"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func startTokenCleanup(ctx context.Context, tokens repository.TokenRepository) {
	ticker := time.NewTicker(time.Hour)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				purgeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				if n, err := tokens.PurgeExpired(purgeCtx, time.Now().UTC()); err != nil {
					log.Printf("token blacklist cleanup error: %v", err)
				} else if n > 0 {
					log.Printf("Purged %d expired blacklisted tokens", n)
				}
				cancel()
			}
		}
	}()
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	initCtx, initCancel := context.WithTimeout(context.Background(), 30*time.Second)
	db, err := database.Open(initCtx, cfg)
	initCancel()
	if err != nil {
		log.Fatalf("Failed to initialize %s database: %v", cfg.DBEngine, err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Printf("Error closing database: %v", err)
		}
	}()

	repos := repository.New(db)

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	startTokenCleanup(bgCtx, repos.Tokens)

	q := queue.New(
		repos.Catalog,
		cfg,
		queue.WithJobRepository(repos.ConversionJobs),
		queue.WithSettingsRepository(repos.Settings),
	)
	q.Start()

	r := chi.NewRouter()

	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(chimw.ClientIPFromRemoteAddr)
	if len(cfg.CORSOrigins) > 0 {
		r.Use(middleware.CORS(cfg.CORSOrigins))
	}
	// Only compress text assets and JSON. HLS segments and posters are already
	// compressed; gzipping them burns CPU that ffmpeg wants.
	r.Use(chimw.Compress(5,
		"text/html",
		"text/css",
		"application/javascript",
		"application/json",
		"image/svg+xml",
	))

	var spa http.Handler
	if cfg.ServeUI {
		var uiFS = web.Dist()
		if cfg.UIDir != "" {
			log.Printf("Serving UI from directory %s", cfg.UIDir)
			uiFS = os.DirFS(cfg.UIDir)
		} else {
			log.Printf("Serving embedded UI")
		}
		spa = web.NewHandler(uiFS)
		handlers.RegisterRuntimeConfig(r, cfg)
	}

	handlers.RegisterFallback(r, spa)
	handlers.RegisterHealthRoutes(r, db)
	handlers.RegisterAuthRoutes(r, repos.Users, repos.Tokens, cfg)
	handlers.RegisterUserRoutes(r, repos.Users, repos.Tokens, cfg)
	handlers.RegisterViewerRoutes(r, repos.Viewers, repos.Tokens, cfg)
	handlers.RegisterVideoRoutes(r, repos.Catalog, repos.Tokens, cfg, q)
	handlers.RegisterGenresRoutes(r, repos.Genres, repos.Tokens, cfg)
	handlers.RegisterCastRoutes(r, repos.Cast, repos.Tokens, cfg)
	handlers.RegisterSettingsRoutes(r, repos.Settings, repos.Tokens, cfg)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 30 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("FloxFlix server (version %s, db=%s) starting on :%s", version, cfg.DBEngine, cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")
	bgCancel()
	q.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}
	log.Println("Server stopped")
}
