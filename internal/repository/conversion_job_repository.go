package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type conversionJobRepository struct{ db *database.DB }

func NewConversionJobRepository(db *database.DB) ConversionJobRepository {
	return &conversionJobRepository{db: db}
}

const conversionJobSelectCols = `id, catalog_item_id, season_number, episode_number, content_type, input_path, output_dir, output_name, thumbnail_path, duration_seconds, status, progress_percent, attempts, max_attempts, last_error, source, worker_id, claimed_at, queued_at, completed_at`

const conversionJobSelectColsAliased = `j.id, j.catalog_item_id, j.season_number, j.episode_number, j.content_type, j.input_path, j.output_dir, j.output_name, j.thumbnail_path, j.duration_seconds, j.status, j.progress_percent, j.attempts, j.max_attempts, j.last_error, j.source, j.worker_id, j.claimed_at, j.queued_at, j.completed_at`

func (r *conversionJobRepository) scanJob(row interface{ Scan(...any) error }) (*models.ConversionJob, error) {
	var (
		job           models.ConversionJob
		seasonNum     sql.NullInt64
		episodeNum    sql.NullInt64
		thumbnailPath sql.NullString
		duration      sql.NullFloat64
		lastError     sql.NullString
		workerID      sql.NullString
		claimedAtRaw  any
		queuedAtRaw   any
		completedRaw  any
	)
	err := row.Scan(
		&job.ID, &job.CatalogItemID, &seasonNum, &episodeNum,
		&job.ContentType, &job.InputPath, &job.OutputDir, &job.OutputName,
		&thumbnailPath, &duration, &job.Status, &job.ProgressPercent,
		&job.Attempts, &job.MaxAttempts, &lastError, &job.Source,
		&workerID, &claimedAtRaw, &queuedAtRaw, &completedRaw,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	job.UUID = job.ID
	if seasonNum.Valid {
		v := int(seasonNum.Int64)
		job.SeasonNumber = &v
	}
	if episodeNum.Valid {
		v := int(episodeNum.Int64)
		job.EpisodeNumber = &v
	}
	job.ThumbnailPath = thumbnailPath.String
	job.DurationSeconds = duration.Float64
	job.LastError = lastError.String
	job.WorkerID = workerID.String
	if t, err := parseTimeValue(claimedAtRaw); err == nil && !t.IsZero() {
		job.ClaimedAt = &t
	}
	if t, err := parseTimeValue(queuedAtRaw); err == nil {
		job.QueuedAt = t
	}
	if t, err := parseTimeValue(completedRaw); err == nil && !t.IsZero() {
		job.CompletedAt = &t
	}
	return &job, nil
}

func (r *conversionJobRepository) Enqueue(ctx context.Context, job *models.ConversionJob) error {
	now := time.Now().UTC()
	if job.ID == "" {
		job.ID = NewID()
	}
	job.UUID = job.ID
	if job.Status == "" {
		job.Status = models.ConversionJobStatusPending
	}
	if job.MaxAttempts <= 0 {
		job.MaxAttempts = 3
	}
	if job.Source == "" {
		job.Source = "http"
	}
	if job.QueuedAt.IsZero() {
		job.QueuedAt = now
	}

	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO conversion_jobs (
			id, catalog_item_id, season_number, episode_number, content_type,
			input_path, output_dir, output_name, thumbnail_path, duration_seconds,
			status, progress_percent, attempts, max_attempts, last_error,
			source, worker_id, claimed_at, queued_at, completed_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`),
		job.ID, job.CatalogItemID, nullIntPtr(job.SeasonNumber), nullIntPtr(job.EpisodeNumber), job.ContentType,
		job.InputPath, job.OutputDir, job.OutputName, nullString(job.ThumbnailPath), nullFloat(job.DurationSeconds),
		job.Status, job.ProgressPercent, job.Attempts, job.MaxAttempts, nullString(job.LastError),
		job.Source, nullString(job.WorkerID), nullTimestamp(r.db, job.ClaimedAt),
		r.db.Timestamp(job.QueuedAt), nullTimestamp(r.db, job.CompletedAt),
	)
	return mapErr(r.db, err)
}

func (r *conversionJobRepository) GetByID(ctx context.Context, id string) (*models.ConversionJob, error) {
	if !isValidUUID(id) {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT `+conversionJobSelectCols+` FROM conversion_jobs WHERE id = ?`),
		id,
	)
	return r.scanJob(row)
}

func (r *conversionJobRepository) List(ctx context.Context, status string) ([]models.ConversionJob, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if status != "" {
		rows, err = r.db.SQL().QueryContext(ctx,
			r.db.Rebind(`SELECT `+conversionJobSelectCols+` FROM conversion_jobs WHERE status = ? ORDER BY queued_at ASC, id ASC`),
			status,
		)
	} else {
		rows, err = r.db.SQL().QueryContext(ctx,
			`SELECT `+conversionJobSelectCols+` FROM conversion_jobs ORDER BY queued_at ASC, id ASC`,
		)
	}
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.ConversionJob, 0)
	for rows.Next() {
		job, err := r.scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *job)
	}
	return out, rows.Err()
}

func (r *conversionJobRepository) ListByCatalogItem(ctx context.Context, catalogID string) ([]models.ConversionJob, error) {
	if !isValidUUID(catalogID) {
		return []models.ConversionJob{}, nil
	}
	rows, err := r.db.SQL().QueryContext(ctx,
		r.db.Rebind(`SELECT `+conversionJobSelectCols+` FROM conversion_jobs WHERE catalog_item_id = ? ORDER BY queued_at DESC, id DESC`),
		catalogID,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.ConversionJob, 0)
	for rows.Next() {
		job, err := r.scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *job)
	}
	return out, rows.Err()
}

func (r *conversionJobRepository) ClaimNext(ctx context.Context, workerID string) (*models.ConversionJob, error) {
	now := time.Now().UTC()

	if r.db.Engine() == "postgres" {
		row := r.db.SQL().QueryRowContext(ctx, r.db.Rebind(`
			WITH next_job AS (
				SELECT id
				FROM conversion_jobs
				WHERE status = 'pending'
				ORDER BY queued_at ASC, id ASC
				FOR UPDATE SKIP LOCKED
				LIMIT 1
			)
			UPDATE conversion_jobs j
			SET status     = 'processing',
			    worker_id  = ?,
			    claimed_at = ?,
			    attempts   = attempts + 1
			FROM next_job
			WHERE j.id = next_job.id
			RETURNING `+conversionJobSelectColsAliased),
			nullString(workerID), r.db.Timestamp(now),
		)
		return r.scanJob(row)
	}

	// SQLite: serialize claim via BEGIN IMMEDIATE + UPDATE ... RETURNING.
	conn, err := r.db.SQL().Conn(ctx)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return nil, mapErr(r.db, err)
	}

	row := conn.QueryRowContext(ctx, `
		UPDATE conversion_jobs
		SET status     = 'processing',
		    worker_id  = ?,
		    claimed_at = ?,
		    attempts   = attempts + 1
		WHERE id = (
			SELECT id
			FROM conversion_jobs
			WHERE status = 'pending'
			ORDER BY queued_at ASC, id ASC
			LIMIT 1
		)
		RETURNING `+conversionJobSelectCols,
		nullString(workerID), r.db.Timestamp(now),
	)
	job, err := r.scanJob(row)
	if err != nil {
		_, _ = conn.ExecContext(ctx, `ROLLBACK`)
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		_, _ = conn.ExecContext(ctx, `ROLLBACK`)
		return nil, mapErr(r.db, err)
	}
	return job, nil
}

func (r *conversionJobRepository) UpdateProgress(ctx context.Context, id string, progressPercent float64) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	if progressPercent < 0 {
		progressPercent = 0
	} else if progressPercent > 100 {
		progressPercent = 100
	}
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE conversion_jobs SET progress_percent = ? WHERE id = ?`),
		progressPercent, id,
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

func (r *conversionJobRepository) MarkCompleted(ctx context.Context, id string, durationSeconds float64, thumbnailPath string) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	now := time.Now().UTC()
	sets := []string{
		"status = 'completed'",
		"progress_percent = 100",
		"last_error = NULL",
		"completed_at = ?",
	}
	args := []any{r.db.Timestamp(now)}

	if durationSeconds > 0 {
		sets = append(sets, "duration_seconds = ?")
		args = append(args, durationSeconds)
	}
	if thumbnailPath != "" {
		sets = append(sets, "thumbnail_path = ?")
		args = append(args, thumbnailPath)
	}

	args = append(args, id)
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE conversion_jobs SET `+strings.Join(sets, ", ")+` WHERE id = ?`),
		args...,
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

func (r *conversionJobRepository) MarkFailed(ctx context.Context, id string, lastErr string) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	now := time.Now().UTC()
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE conversion_jobs SET status = 'failed', last_error = ?, completed_at = ? WHERE id = ?`),
		nullString(lastErr), r.db.Timestamp(now), id,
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

func (r *conversionJobRepository) Retry(ctx context.Context, id string, lastErr string) (bool, error) {
	if !isValidUUID(id) {
		return false, ErrNotFound
	}
	now := time.Now().UTC()
	var newStatus string
	err := r.db.SQL().QueryRowContext(ctx, r.db.Rebind(`
		UPDATE conversion_jobs
		SET status           = CASE WHEN attempts < max_attempts THEN 'pending' ELSE 'failed' END,
		    worker_id        = CASE WHEN attempts < max_attempts THEN NULL ELSE worker_id END,
		    claimed_at       = CASE WHEN attempts < max_attempts THEN NULL ELSE claimed_at END,
		    progress_percent = CASE WHEN attempts < max_attempts THEN 0 ELSE progress_percent END,
		    completed_at     = CASE WHEN attempts < max_attempts THEN NULL ELSE ? END,
		    last_error       = ?
		WHERE id = ?
		RETURNING status
	`), r.db.Timestamp(now), nullString(lastErr), id).Scan(&newStatus)
	if err != nil {
		return false, mapErr(r.db, err)
	}
	return newStatus == models.ConversionJobStatusPending, nil
}

func (r *conversionJobRepository) Cancel(ctx context.Context, id string) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	now := time.Now().UTC()
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE conversion_jobs SET status = 'cancelled', completed_at = ? WHERE id = ? AND status IN ('pending', 'processing')`),
		r.db.Timestamp(now), id,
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

func (r *conversionJobRepository) ResetOrphaned(ctx context.Context, claimedBefore time.Time) (int64, error) {
	var (
		res sql.Result
		err error
	)
	if claimedBefore.IsZero() {
		res, err = r.db.SQL().ExecContext(ctx, `
			UPDATE conversion_jobs
			SET status = 'pending', worker_id = NULL, claimed_at = NULL, progress_percent = 0
			WHERE status = 'processing'
		`)
	} else {
		res, err = r.db.SQL().ExecContext(ctx, r.db.Rebind(`
			UPDATE conversion_jobs
			SET status = 'pending', worker_id = NULL, claimed_at = NULL, progress_percent = 0
			WHERE status = 'processing' AND (claimed_at IS NULL OR claimed_at < ?)
		`), r.db.Timestamp(claimedBefore))
	}
	if err != nil {
		return 0, mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (r *conversionJobRepository) DeleteFinished(ctx context.Context, olderThan time.Time) (int64, error) {
	var (
		res sql.Result
		err error
	)
	if olderThan.IsZero() {
		res, err = r.db.SQL().ExecContext(ctx, `
			DELETE FROM conversion_jobs
			WHERE status IN ('completed', 'failed', 'cancelled')
		`)
	} else {
		res, err = r.db.SQL().ExecContext(ctx, r.db.Rebind(`
			DELETE FROM conversion_jobs
			WHERE status IN ('completed', 'failed', 'cancelled')
			  AND completed_at IS NOT NULL
			  AND completed_at < ?
		`), r.db.Timestamp(olderThan))
	}
	if err != nil {
		return 0, mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
