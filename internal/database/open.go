package database

import (
	"context"
	"fmt"
	"log"

	"github.com/floxflix/floxflix/internal/config"
)

// Open initializes the configured database backend (PostgreSQL or embedded SQLite)
// and runs all pending schema migrations.
func Open(ctx context.Context, cfg *config.Config) (*DB, error) {
	switch cfg.DBEngine {
	case "postgres":
		log.Printf("Connecting to PostgreSQL database")
		return OpenPostgres(ctx, cfg.DatabaseURL)
	case "sqlite", "":
		log.Printf("Opening embedded SQLite database: %s", cfg.SQLitePath)
		return OpenSQLite(ctx, cfg.SQLitePath)
	default:
		return nil, fmt.Errorf("unsupported DB_ENGINE %q", cfg.DBEngine)
	}
}
