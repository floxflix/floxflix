package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type tokenRepository struct{ db *database.DB }

func NewTokenRepository(db *database.DB) TokenRepository {
	return &tokenRepository{db: db}
}

func (r *tokenRepository) Blacklist(ctx context.Context, tok models.BlacklistedToken) error {
	now := tok.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO token_blacklist (jti, created_at, expires_at)
		VALUES (?, ?, ?)
		ON CONFLICT (jti) DO NOTHING
	`), tok.JTI, r.db.Timestamp(now), r.db.Timestamp(tok.ExpiresAt))
	return mapErr(r.db, err)
}

func (r *tokenRepository) IsBlacklisted(ctx context.Context, jti string) (bool, error) {
	var exists int
	err := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT 1 FROM token_blacklist WHERE jti = ? LIMIT 1`),
		jti,
	).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, mapErr(r.db, err)
	}
	return true, nil
}

func (r *tokenRepository) PurgeExpired(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`DELETE FROM token_blacklist WHERE expires_at < ?`),
		r.db.Timestamp(before),
	)
	if err != nil {
		return 0, mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
