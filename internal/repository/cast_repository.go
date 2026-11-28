package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type castRepository struct{ db *database.DB }

func NewCastRepository(db *database.DB) CastRepository {
	return &castRepository{db: db}
}

func (r *castRepository) scanCast(row interface{ Scan(...any) error }) (*models.Cast, error) {
	var (
		cm           models.Cast
		birthDate    sql.NullString
		nationality  sql.NullString
		gender       sql.NullString
		createdAtRaw any
		updatedAtRaw any
	)
	if err := row.Scan(&cm.ID, &cm.Name, &birthDate, &nationality, &gender, &createdAtRaw, &updatedAtRaw); err != nil {
		return nil, mapErr(r.db, err)
	}
	cm.UUID = cm.ID
	cm.BirthDate = birthDate.String
	cm.Nationality = nationality.String
	cm.Gender = gender.String
	if t, err := parseTimeValue(createdAtRaw); err == nil {
		cm.CreatedAt = t
	}
	if t, err := parseTimeValue(updatedAtRaw); err == nil {
		cm.UpdatedAt = t
	}
	return &cm, nil
}

func (r *castRepository) List(ctx context.Context) ([]models.Cast, error) {
	rows, err := r.db.SQL().QueryContext(ctx, `SELECT id, name, birth_date, nationality, gender, created_at, updated_at FROM cast_members ORDER BY LOWER(name) ASC`)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.Cast, 0)
	for rows.Next() {
		cm, err := r.scanCast(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *cm)
	}
	return out, rows.Err()
}

func (r *castRepository) GetByID(ctx context.Context, id string) (*models.Cast, error) {
	if !isValidUUID(id) {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT id, name, birth_date, nationality, gender, created_at, updated_at FROM cast_members WHERE id = ?`),
		id,
	)
	return r.scanCast(row)
}

func (r *castRepository) Create(ctx context.Context, member *models.Cast) error {
	now := time.Now().UTC()
	if member.ID == "" {
		member.ID = NewID()
	}
	member.UUID = member.ID
	if member.CreatedAt.IsZero() {
		member.CreatedAt = now
	}
	if member.UpdatedAt.IsZero() {
		member.UpdatedAt = member.CreatedAt
	}
	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO cast_members (id, name, birth_date, nationality, gender, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`),
		member.ID, member.Name, nullString(member.BirthDate),
		nullString(member.Nationality), nullString(member.Gender),
		r.db.Timestamp(member.CreatedAt), r.db.Timestamp(member.UpdatedAt),
	)
	return mapErr(r.db, err)
}

func (r *castRepository) Update(ctx context.Context, id string, patch CastPatch) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	sets := []string{"updated_at = ?"}
	args := []any{r.db.Timestamp(time.Now().UTC())}

	if patch.Name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *patch.Name)
	}
	if patch.BirthDate != nil {
		sets = append(sets, "birth_date = ?")
		args = append(args, nullString(*patch.BirthDate))
	}
	if patch.Nationality != nil {
		sets = append(sets, "nationality = ?")
		args = append(args, nullString(*patch.Nationality))
	}
	if patch.Gender != nil {
		sets = append(sets, "gender = ?")
		args = append(args, nullString(*patch.Gender))
	}

	args = append(args, id)
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE cast_members SET `+strings.Join(sets, ", ")+` WHERE id = ?`),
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

func (r *castRepository) Delete(ctx context.Context, id string) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`DELETE FROM cast_members WHERE id = ?`), id)
	if err != nil {
		return mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
