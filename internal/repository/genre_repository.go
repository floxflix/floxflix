package repository

import (
	"context"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type genreRepository struct{ db *database.DB }

func NewGenreRepository(db *database.DB) GenreRepository {
	return &genreRepository{db: db}
}

func (r *genreRepository) scanGenre(row interface{ Scan(...any) error }) (*models.Genre, error) {
	var (
		gr           models.Genre
		createdAtRaw any
		updatedAtRaw any
	)
	if err := row.Scan(&gr.ID, &gr.Genre, &createdAtRaw, &updatedAtRaw); err != nil {
		return nil, mapErr(r.db, err)
	}
	gr.UUID = gr.ID
	if t, err := parseTimeValue(createdAtRaw); err == nil {
		gr.CreatedAt = t
	}
	if t, err := parseTimeValue(updatedAtRaw); err == nil {
		gr.UpdatedAt = t
	}
	return &gr, nil
}

func (r *genreRepository) List(ctx context.Context) ([]models.Genre, error) {
	rows, err := r.db.SQL().QueryContext(ctx, `SELECT id, name, created_at, updated_at FROM genres ORDER BY LOWER(name) ASC`)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.Genre, 0)
	for rows.Next() {
		gr, err := r.scanGenre(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *gr)
	}
	return out, rows.Err()
}

func (r *genreRepository) GetByID(ctx context.Context, id string) (*models.Genre, error) {
	if !isValidUUID(id) {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx, r.db.Rebind(`SELECT id, name, created_at, updated_at FROM genres WHERE id = ?`), id)
	return r.scanGenre(row)
}

func (r *genreRepository) Create(ctx context.Context, genre *models.Genre) error {
	now := time.Now().UTC()
	if genre.ID == "" {
		genre.ID = NewID()
	}
	genre.UUID = genre.ID
	if genre.CreatedAt.IsZero() {
		genre.CreatedAt = now
	}
	if genre.UpdatedAt.IsZero() {
		genre.UpdatedAt = genre.CreatedAt
	}
	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO genres (id, name, created_at, updated_at)
		VALUES (?, ?, ?, ?)
	`), genre.ID, genre.Genre, r.db.Timestamp(genre.CreatedAt), r.db.Timestamp(genre.UpdatedAt))
	return mapErr(r.db, err)
}

func (r *genreRepository) Update(ctx context.Context, id, name string) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		UPDATE genres SET name = ?, updated_at = ? WHERE id = ?
	`), name, r.db.Timestamp(time.Now().UTC()), id)
	if err != nil {
		return mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *genreRepository) Delete(ctx context.Context, id string) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`DELETE FROM genres WHERE id = ?`), id)
	if err != nil {
		return mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
