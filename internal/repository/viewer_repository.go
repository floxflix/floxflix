package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type viewerRepository struct{ db *database.DB }

func NewViewerRepository(db *database.DB) ViewerRepository {
	return &viewerRepository{db: db}
}

const viewerSelectCols = `id, user_id, name, color, pin_hash, use_pin, status, max_maturity_rating, preferred_audio_lang, preferred_subtitle_lang, created_at, updated_at`

func (r *viewerRepository) scanViewer(row interface{ Scan(...any) error }) (*models.Viewer, error) {
	var (
		vw           models.Viewer
		pinHash      sql.NullString
		status       sql.NullString
		maxMaturity  sql.NullString
		prefAudio    sql.NullString
		prefSub      sql.NullString
		createdAtRaw any
		updatedAtRaw any
	)
	err := row.Scan(
		&vw.ID, &vw.UserUUID, &vw.Name, &vw.Color, &pinHash, &vw.UsePin,
		&status, &maxMaturity, &prefAudio, &prefSub, &createdAtRaw, &updatedAtRaw,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	vw.UUID = vw.ID
	vw.Pin = pinHash.String
	vw.Status = status.String
	vw.MaxMaturityRating = maxMaturity.String
	vw.PreferredAudioLang = prefAudio.String
	vw.PreferredSubtitleLang = prefSub.String
	if t, err := parseTimeValue(createdAtRaw); err == nil {
		vw.CreatedAt = t
	}
	if t, err := parseTimeValue(updatedAtRaw); err == nil && !t.IsZero() {
		vw.UpdatedAt = &t
	}
	return &vw, nil
}

func (r *viewerRepository) ListByUser(ctx context.Context, userID string) ([]models.Viewer, error) {
	if !isValidUUID(userID) {
		return []models.Viewer{}, nil
	}
	rows, err := r.db.SQL().QueryContext(ctx,
		r.db.Rebind(`SELECT `+viewerSelectCols+` FROM viewers WHERE user_id = ? ORDER BY created_at ASC`),
		userID,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	out := make([]models.Viewer, 0)
	for rows.Next() {
		vw, err := r.scanViewer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *vw)
	}
	return out, rows.Err()
}

func (r *viewerRepository) GetByIDAndUser(ctx context.Context, id, userID string) (*models.Viewer, error) {
	if !isValidUUID(id) || !isValidUUID(userID) {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT `+viewerSelectCols+` FROM viewers WHERE id = ? AND user_id = ?`),
		id, userID,
	)
	return r.scanViewer(row)
}

func (r *viewerRepository) Create(ctx context.Context, viewer *models.Viewer) error {
	now := time.Now().UTC()
	if viewer.ID == "" {
		viewer.ID = NewID()
	}
	viewer.UUID = viewer.ID
	if viewer.Color == "" {
		viewer.Color = "#1890ff"
	}
	if viewer.Status == "" {
		viewer.Status = "active"
	}
	if viewer.CreatedAt.IsZero() {
		viewer.CreatedAt = now
	}
	_, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`
		INSERT INTO viewers (id, user_id, name, color, pin_hash, use_pin, status, max_maturity_rating, preferred_audio_lang, preferred_subtitle_lang, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`),
		viewer.ID, viewer.UserUUID, viewer.Name, viewer.Color,
		nullString(viewer.Pin), viewer.UsePin, viewer.Status,
		nullString(viewer.MaxMaturityRating), nullString(viewer.PreferredAudioLang),
		nullString(viewer.PreferredSubtitleLang),
		r.db.Timestamp(viewer.CreatedAt), r.db.Timestamp(viewer.CreatedAt),
	)
	return mapErr(r.db, err)
}

func (r *viewerRepository) Update(ctx context.Context, id, userID string, patch ViewerPatch) error {
	if !isValidUUID(id) || !isValidUUID(userID) {
		return ErrNotFound
	}
	sets := []string{"updated_at = ?"}
	args := []any{r.db.Timestamp(time.Now().UTC())}

	if patch.Name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *patch.Name)
	}
	if patch.Color != nil {
		sets = append(sets, "color = ?")
		args = append(args, *patch.Color)
	}
	if patch.PinHash != nil {
		sets = append(sets, "pin_hash = ?")
		args = append(args, nullString(*patch.PinHash))
	}
	if patch.UsePin != nil {
		sets = append(sets, "use_pin = ?")
		args = append(args, *patch.UsePin)
	}
	if patch.Status != nil {
		sets = append(sets, "status = ?")
		args = append(args, *patch.Status)
	}
	if patch.MaxMaturityRating != nil {
		sets = append(sets, "max_maturity_rating = ?")
		args = append(args, nullString(*patch.MaxMaturityRating))
	}
	if patch.PreferredAudioLang != nil {
		sets = append(sets, "preferred_audio_lang = ?")
		args = append(args, nullString(*patch.PreferredAudioLang))
	}
	if patch.PreferredSubtitleLang != nil {
		sets = append(sets, "preferred_subtitle_lang = ?")
		args = append(args, nullString(*patch.PreferredSubtitleLang))
	}

	args = append(args, id, userID)
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE viewers SET `+strings.Join(sets, ", ")+` WHERE id = ? AND user_id = ?`),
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

func (r *viewerRepository) Delete(ctx context.Context, id, userID string) error {
	if !isValidUUID(id) || !isValidUUID(userID) {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`DELETE FROM viewers WHERE id = ? AND user_id = ?`),
		id, userID,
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
