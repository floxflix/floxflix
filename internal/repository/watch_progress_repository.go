package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type watchProgressRepository struct{ db *database.DB }

func NewWatchProgressRepository(db *database.DB) WatchProgressRepository {
	return &watchProgressRepository{db: db}
}

const watchProgressSelectCols = `viewer_id, catalog_item_id, season_number, episode_number, position_seconds, duration_seconds, completed, completed_at, updated_at`

func (r *watchProgressRepository) scanProgress(row interface{ Scan(...any) error }) (*models.WatchProgress, error) {
	var (
		wp           models.WatchProgress
		completedRaw any
		updatedAtRaw any
	)
	err := row.Scan(
		&wp.ViewerID, &wp.CatalogItemID, &wp.SeasonNumber, &wp.EpisodeNumber,
		&wp.PositionSeconds, &wp.DurationSeconds, &wp.Completed,
		&completedRaw, &updatedAtRaw,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	if t, err := parseTimeValue(completedRaw); err == nil && !t.IsZero() {
		wp.CompletedAt = &t
	}
	if t, err := parseTimeValue(updatedAtRaw); err == nil {
		wp.UpdatedAt = t
	}
	return &wp, nil
}

func (r *watchProgressRepository) Upsert(ctx context.Context, progress *models.WatchProgress) error {
	now := progress.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
		progress.UpdatedAt = now
	}

	completedAtExpr := "NULL"
	if progress.Completed {
		if progress.CompletedAt == nil || progress.CompletedAt.IsZero() {
			t := now
			progress.CompletedAt = &t
		}
		completedAtExpr = "COALESCE(watch_progress.completed_at, EXCLUDED.completed_at)"
	} else {
		progress.CompletedAt = nil
	}

	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO watch_progress (
			viewer_id, catalog_item_id, season_number, episode_number,
			position_seconds, duration_seconds, completed, completed_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (viewer_id, catalog_item_id, season_number, episode_number)
		DO UPDATE SET
			position_seconds = EXCLUDED.position_seconds,
			duration_seconds = EXCLUDED.duration_seconds,
			completed        = EXCLUDED.completed,
			completed_at     = `+completedAtExpr+`,
			updated_at       = EXCLUDED.updated_at
	`),
		progress.ViewerID, progress.CatalogItemID, progress.SeasonNumber, progress.EpisodeNumber,
		progress.PositionSeconds, progress.DurationSeconds, progress.Completed,
		nullTimestamp(r.db, progress.CompletedAt), r.db.Timestamp(now),
	)
	return mapErr(r.db, err)
}

func (r *watchProgressRepository) Get(ctx context.Context, viewerID, catalogID string, seasonNumber, episodeNumber int) (*models.WatchProgress, error) {
	if !isValidUUID(viewerID) || !isValidUUID(catalogID) {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT `+watchProgressSelectCols+` FROM watch_progress WHERE viewer_id = ? AND catalog_item_id = ? AND season_number = ? AND episode_number = ?`),
		viewerID, catalogID, seasonNumber, episodeNumber,
	)
	return r.scanProgress(row)
}

func (r *watchProgressRepository) ListByViewerAndCatalog(ctx context.Context, viewerID, catalogID string) ([]models.WatchProgress, error) {
	if !isValidUUID(viewerID) || !isValidUUID(catalogID) {
		return []models.WatchProgress{}, nil
	}
	rows, err := r.db.SQL().QueryContext(ctx,
		r.db.Rebind(`SELECT `+watchProgressSelectCols+` FROM watch_progress WHERE viewer_id = ? AND catalog_item_id = ? ORDER BY season_number ASC, episode_number ASC`),
		viewerID, catalogID,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.WatchProgress, 0)
	for rows.Next() {
		wp, err := r.scanProgress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *wp)
	}
	return out, rows.Err()
}

func (r *watchProgressRepository) ListContinueWatching(ctx context.Context, viewerID string, limit int) ([]models.ContinueWatchingItem, error) {
	if !isValidUUID(viewerID) {
		return []models.ContinueWatchingItem{}, nil
	}
	if limit <= 0 {
		limit = 20
	}

	var query string
	if r.db.Engine() == "postgres" {
		query = r.db.Rebind(`
			WITH latest_per_item AS (
				SELECT DISTINCT ON (catalog_item_id)
					catalog_item_id, season_number, episode_number,
					position_seconds, duration_seconds, updated_at
				FROM watch_progress
				WHERE viewer_id = ?
				  AND completed = FALSE
				ORDER BY catalog_item_id, updated_at DESC, season_number DESC, episode_number DESC
			)
			SELECT l.catalog_item_id, l.season_number, l.episode_number,
			       l.position_seconds, l.duration_seconds, l.updated_at,
			       c.title, c.type, c.bg_image
			FROM latest_per_item l
			JOIN catalog_items c ON c.id = l.catalog_item_id
			WHERE c.status = 'Ready'
			ORDER BY l.updated_at DESC
			LIMIT ?
		`)
	} else {
		query = `
			WITH ranked AS (
				SELECT catalog_item_id, season_number, episode_number,
				       position_seconds, duration_seconds, updated_at,
				       ROW_NUMBER() OVER (
				           PARTITION BY catalog_item_id
				           ORDER BY updated_at DESC, season_number DESC, episode_number DESC
				       ) AS rn
				FROM watch_progress
				WHERE viewer_id = ?
				  AND completed = 0
			)
			SELECT r.catalog_item_id, r.season_number, r.episode_number,
			       r.position_seconds, r.duration_seconds, r.updated_at,
			       c.title, c.type, c.bg_image
			FROM ranked r
			JOIN catalog_items c ON c.id = r.catalog_item_id
			WHERE r.rn = 1
			  AND c.status = 'Ready'
			ORDER BY r.updated_at DESC
			LIMIT ?
		`
	}

	rows, err := r.db.SQL().QueryContext(ctx, query, viewerID, limit)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.ContinueWatchingItem, 0)
	for rows.Next() {
		var (
			item         models.ContinueWatchingItem
			updatedAtRaw any
			bgImage      sql.NullString
		)
		if err := rows.Scan(
			&item.CatalogItemID, &item.SeasonNumber, &item.EpisodeNumber,
			&item.PositionSeconds, &item.DurationSeconds, &updatedAtRaw,
			&item.Title, &item.Type, &bgImage,
		); err != nil {
			return nil, mapErr(r.db, err)
		}
		item.BGImage = bgImage.String
		if t, err := parseTimeValue(updatedAtRaw); err == nil {
			item.UpdatedAt = t
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *watchProgressRepository) Delete(ctx context.Context, viewerID, catalogID string, seasonNumber, episodeNumber int) error {
	if !isValidUUID(viewerID) || !isValidUUID(catalogID) {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`DELETE FROM watch_progress WHERE viewer_id = ? AND catalog_item_id = ? AND season_number = ? AND episode_number = ?`),
		viewerID, catalogID, seasonNumber, episodeNumber,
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

func (r *watchProgressRepository) DeleteByCatalogItem(ctx context.Context, viewerID, catalogID string) error {
	if !isValidUUID(viewerID) || !isValidUUID(catalogID) {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`DELETE FROM watch_progress WHERE viewer_id = ? AND catalog_item_id = ?`),
		viewerID, catalogID,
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

func (r *watchProgressRepository) PurgeOlderThan(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`DELETE FROM watch_progress WHERE updated_at < ?`),
		r.db.Timestamp(before),
	)
	if err != nil {
		return 0, mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
