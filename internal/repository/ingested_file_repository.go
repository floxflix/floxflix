package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type ingestedFileRepository struct{ db *database.DB }

func NewIngestedFileRepository(db *database.DB) IngestedFileRepository {
	return &ingestedFileRepository{db: db}
}

const ingestedFileSelectCols = `file_unique_id, catalog_item_id, season_number, episode_number, ingested_at`

func (r *ingestedFileRepository) scanFile(row interface{ Scan(...any) error }) (*models.IngestedFile, error) {
	var (
		f             models.IngestedFile
		seasonNum     sql.NullInt64
		episodeNum    sql.NullInt64
		ingestedAtRaw any
	)
	err := row.Scan(
		&f.FileUniqueID, &f.CatalogItemID, &seasonNum, &episodeNum, &ingestedAtRaw,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	if seasonNum.Valid {
		v := int(seasonNum.Int64)
		f.SeasonNumber = &v
	}
	if episodeNum.Valid {
		v := int(episodeNum.Int64)
		f.EpisodeNumber = &v
	}
	if t, err := parseTimeValue(ingestedAtRaw); err == nil {
		f.IngestedAt = t
	}
	return &f, nil
}

func (r *ingestedFileRepository) Record(ctx context.Context, file *models.IngestedFile) error {
	now := file.IngestedAt
	if now.IsZero() {
		now = time.Now().UTC()
		file.IngestedAt = now
	}
	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO ingested_files (file_unique_id, catalog_item_id, season_number, episode_number, ingested_at)
		VALUES (?, ?, ?, ?, ?)
	`),
		file.FileUniqueID, file.CatalogItemID,
		nullIntPtr(file.SeasonNumber), nullIntPtr(file.EpisodeNumber),
		r.db.Timestamp(now),
	)
	return mapErr(r.db, err)
}

func (r *ingestedFileRepository) GetByUniqueID(ctx context.Context, fileUniqueID string) (*models.IngestedFile, error) {
	if fileUniqueID == "" {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT `+ingestedFileSelectCols+` FROM ingested_files WHERE file_unique_id = ?`),
		fileUniqueID,
	)
	return r.scanFile(row)
}

func (r *ingestedFileRepository) Exists(ctx context.Context, fileUniqueID string) (bool, error) {
	if fileUniqueID == "" {
		return false, nil
	}
	var exists int
	err := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT 1 FROM ingested_files WHERE file_unique_id = ? LIMIT 1`),
		fileUniqueID,
	).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, mapErr(r.db, err)
	}
	return true, nil
}

func (r *ingestedFileRepository) ListByCatalogItem(ctx context.Context, catalogID string) ([]models.IngestedFile, error) {
	if !isValidUUID(catalogID) {
		return []models.IngestedFile{}, nil
	}
	rows, err := r.db.SQL().QueryContext(ctx,
		r.db.Rebind(`SELECT `+ingestedFileSelectCols+` FROM ingested_files WHERE catalog_item_id = ? ORDER BY ingested_at DESC, file_unique_id ASC`),
		catalogID,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.IngestedFile, 0)
	for rows.Next() {
		f, err := r.scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

func (r *ingestedFileRepository) Delete(ctx context.Context, fileUniqueID string) error {
	if fileUniqueID == "" {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`DELETE FROM ingested_files WHERE file_unique_id = ?`),
		fileUniqueID,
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
