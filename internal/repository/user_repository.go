package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type userRepository struct{ db *database.DB }

func NewUserRepository(db *database.DB) UserRepository {
	return &userRepository{db: db}
}

const userSelectCols = `id, username, email, password_hash, avatar, role, privileges, profile, token_version, created_at, updated_at`

func (r *userRepository) scanUser(row interface{ Scan(...any) error }) (*models.User, error) {
	var (
		usr          models.User
		avatar       sql.NullString
		role         sql.NullString
		privsRaw     sql.NullString
		profileRaw   sql.NullString
		createdAtRaw any
		updatedAtRaw any
	)
	err := row.Scan(
		&usr.ID, &usr.Username, &usr.Email, &usr.Password,
		&avatar, &role, &privsRaw, &profileRaw, &usr.TokenVersion,
		&createdAtRaw, &updatedAtRaw,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	usr.UUID = usr.ID
	usr.Avatar = avatar.String
	usr.Role = role.String
	if privsRaw.Valid && privsRaw.String != "" {
		_ = json.Unmarshal([]byte(privsRaw.String), &usr.Privileges)
	}
	if usr.Privileges == nil {
		usr.Privileges = []string{}
	}
	if profileRaw.Valid && profileRaw.String != "" {
		var p models.Profile
		if err := json.Unmarshal([]byte(profileRaw.String), &p); err == nil {
			usr.Profile = &p
		}
	}
	if t, err := parseTimeValue(createdAtRaw); err == nil {
		usr.CreatedAt = t
	}
	if t, err := parseTimeValue(updatedAtRaw); err == nil && !t.IsZero() {
		usr.UpdatedAt = &t
	}
	return &usr, nil
}

func (r *userRepository) List(ctx context.Context) ([]models.User, error) {
	rows, err := r.db.SQL().QueryContext(ctx, `SELECT `+userSelectCols+` FROM users ORDER BY created_at ASC`)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	users := make([]models.User, 0)
	for rows.Next() {
		usr, err := r.scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, *usr)
	}
	return users, rows.Err()
}

func (r *userRepository) GetByID(ctx context.Context, id string) (*models.User, error) {
	if !isValidUUID(id) {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx, r.db.Rebind(`SELECT `+userSelectCols+` FROM users WHERE id = ?`), id)
	return r.scanUser(row)
}

func (r *userRepository) GetByUsername(ctx context.Context, username string) (*models.User, error) {
	row := r.db.SQL().QueryRowContext(ctx, r.db.Rebind(`SELECT `+userSelectCols+` FROM users WHERE LOWER(username) = LOWER(?)`), username)
	return r.scanUser(row)
}

func (r *userRepository) ExistsByUsernameOrEmail(ctx context.Context, username, email string) (bool, error) {
	var exists int
	err := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT 1 FROM users WHERE LOWER(username) = LOWER(?) OR LOWER(email) = LOWER(?) LIMIT 1`),
		username, email,
	).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, mapErr(r.db, err)
	}
	return true, nil
}

func (r *userRepository) CreateWithDefaultViewer(ctx context.Context, user *models.User, viewer *models.Viewer) error {
	now := time.Now().UTC()
	if user.ID == "" {
		user.ID = NewID()
	}
	user.UUID = user.ID
	if user.CreatedAt.IsZero() {
		user.CreatedAt = now
	}
	if user.Role == "" {
		user.Role = "user"
	}
	if user.Privileges == nil {
		user.Privileges = []string{"read"}
	}
	if user.TokenVersion == 0 {
		user.TokenVersion = 1
	}

	privsJSON, err := json.Marshal(user.Privileges)
	if err != nil {
		return fmt.Errorf("marshal privileges: %w", err)
	}
	var profileJSON sql.NullString
	if user.Profile != nil {
		b, err := json.Marshal(user.Profile)
		if err != nil {
			return fmt.Errorf("marshal profile: %w", err)
		}
		profileJSON = sql.NullString{String: string(b), Valid: true}
	}

	tx, err := r.db.SQL().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, r.db.Rebind(`
		INSERT INTO users (id, username, email, password_hash, avatar, role, privileges, profile, token_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`),
		user.ID, user.Username, user.Email, user.Password,
		nullString(user.Avatar), user.Role, string(privsJSON), profileJSON,
		user.TokenVersion, r.db.Timestamp(user.CreatedAt), r.db.Timestamp(user.CreatedAt),
	)
	if err != nil {
		return mapErr(r.db, err)
	}

	if viewer != nil {
		if viewer.ID == "" {
			viewer.ID = NewID()
		}
		viewer.UUID = viewer.ID
		viewer.UserUUID = user.ID
		if viewer.Color == "" {
			viewer.Color = "#1890ff"
		}
		if viewer.Status == "" {
			viewer.Status = "active"
		}
		if viewer.CreatedAt.IsZero() {
			viewer.CreatedAt = now
		}
		_, err = tx.ExecContext(ctx, r.db.Rebind(`
			INSERT INTO viewers (id, user_id, name, color, pin_hash, use_pin, status, max_maturity_rating, preferred_audio_lang, preferred_subtitle_lang, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`),
			viewer.ID, viewer.UserUUID, viewer.Name, viewer.Color,
			nullString(viewer.Pin), viewer.UsePin, viewer.Status,
			nullString(viewer.MaxMaturityRating), nullString(viewer.PreferredAudioLang),
			nullString(viewer.PreferredSubtitleLang),
			r.db.Timestamp(viewer.CreatedAt), r.db.Timestamp(viewer.CreatedAt),
		)
		if err != nil {
			return mapErr(r.db, err)
		}
	}

	return tx.Commit()
}

func (r *userRepository) Update(ctx context.Context, id string, patch UserPatch) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	sets := []string{"updated_at = ?"}
	args := []any{r.db.Timestamp(time.Now().UTC())}

	if patch.Username != nil {
		sets = append(sets, "username = ?")
		args = append(args, *patch.Username)
	}
	if patch.Email != nil {
		sets = append(sets, "email = ?")
		args = append(args, *patch.Email)
	}
	if patch.Password != nil {
		sets = append(sets, "password_hash = ?")
		args = append(args, *patch.Password)
	}
	if patch.Avatar != nil {
		sets = append(sets, "avatar = ?")
		args = append(args, nullString(*patch.Avatar))
	}
	if patch.Role != nil {
		sets = append(sets, "role = ?")
		args = append(args, *patch.Role)
	}
	if patch.HasPrivs {
		privs := patch.Privileges
		if privs == nil {
			privs = []string{}
		}
		b, err := json.Marshal(privs)
		if err != nil {
			return err
		}
		sets = append(sets, "privileges = ?")
		args = append(args, string(b))
	}
	if patch.HasProfile {
		if patch.Profile == nil {
			sets = append(sets, "profile = NULL")
		} else {
			b, err := json.Marshal(patch.Profile)
			if err != nil {
				return err
			}
			sets = append(sets, "profile = ?")
			args = append(args, string(b))
		}
	}

	args = append(args, id)
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE users SET `+strings.Join(sets, ", ")+` WHERE id = ?`),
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

func (r *userRepository) Delete(ctx context.Context, id string) error {
	if !isValidUUID(id) {
		return ErrNotFound
	}
	res, err := r.db.SQL().ExecContext(ctx, r.db.Rebind(`DELETE FROM users WHERE id = ?`), id)
	if err != nil {
		return mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
