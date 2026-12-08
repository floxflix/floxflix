package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type settingsRepository struct{ db *database.DB }

func NewSettingsRepository(db *database.DB) SettingsRepository {
	return &settingsRepository{db: db}
}

func (r *settingsRepository) Get(ctx context.Context, key string) (*models.AppSetting, error) {
	if key == "" {
		return nil, ErrNotFound
	}
	var (
		s            models.AppSetting
		valRaw       sql.NullString
		updatedBy    sql.NullString
		updatedAtRaw any
	)
	err := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT key, value, updated_by, updated_at FROM app_settings WHERE key = ?`),
		key,
	).Scan(&s.Key, &valRaw, &updatedBy, &updatedAtRaw)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	if valRaw.Valid {
		s.Value = json.RawMessage(valRaw.String)
	}
	s.UpdatedBy = updatedBy.String
	if t, err := parseTimeValue(updatedAtRaw); err == nil {
		s.UpdatedAt = t
	}
	return &s, nil
}

func (r *settingsRepository) Upsert(ctx context.Context, setting *models.AppSetting) error {
	now := setting.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
		setting.UpdatedAt = now
	}

	var updatedBy sql.NullString
	if setting.UpdatedBy != "" && isValidUUID(setting.UpdatedBy) {
		updatedBy = sql.NullString{String: setting.UpdatedBy, Valid: true}
	}

	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO app_settings (key, value, updated_by, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (key)
		DO UPDATE SET
			value      = EXCLUDED.value,
			updated_by = EXCLUDED.updated_by,
			updated_at = EXCLUDED.updated_at
	`), setting.Key, string(setting.Value), updatedBy, r.db.Timestamp(now))
	return mapErr(r.db, err)
}

func (r *settingsRepository) Delete(ctx context.Context, key string) error {
	if key == "" {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`DELETE FROM app_settings WHERE key = ?`),
		key,
	)
	if err != nil {
		return mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
