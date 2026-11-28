package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

type catalogRepository struct{ db *database.DB }

func NewCatalogRepository(db *database.DB) CatalogRepository {
	return &catalogRepository{db: db}
}

const catalogSelectCols = `
	id, title, type, release_year, rating, maturity_rating, description, bg_image, status,
	file_path, duration_seconds, skip_intro_display_message, intro_start_time, intro_end_time,
	default_next_episode_offset_seconds, source, source_ref, created_at, updated_at
`

func (r *catalogRepository) scanCatalogRow(row interface{ Scan(...any) error }) (*models.CatalogItem, error) {
	var (
		item              models.CatalogItem
		releaseYear       sql.NullInt64
		rating            sql.NullFloat64
		maturity          sql.NullString
		desc              sql.NullString
		bgImage           sql.NullString
		filePath          sql.NullString
		duration          sql.NullFloat64
		skipMsg           sql.NullString
		introStart        sql.NullString
		introEnd          sql.NullString
		defaultNextOffset sql.NullInt64
		source            sql.NullString
		sourceRef         sql.NullString
		createdAtRaw      any
		updatedAtRaw      any
	)
	err := row.Scan(
		&item.ID, &item.Title, &item.Type, &releaseYear, &rating, &maturity, &desc, &bgImage, &item.Status,
		&filePath, &duration, &skipMsg, &introStart, &introEnd, &defaultNextOffset,
		&source, &sourceRef, &createdAtRaw, &updatedAtRaw,
	)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	item.UUID = item.ID
	item.ReleaseYear = int(releaseYear.Int64)
	item.Rating = rating.Float64
	item.MaturityRating = maturity.String
	item.Description = desc.String
	item.BGImage = bgImage.String
	item.FilePath = filePath.String
	item.DurationSeconds = duration.Float64
	item.SkipIntroDisplayMessage = skipMsg.String
	item.IntroStartTime = introStart.String
	item.IntroEndTime = introEnd.String
	if defaultNextOffset.Valid {
		v := int(defaultNextOffset.Int64)
		item.DefaultNextEpisodeOffsetSeconds = &v
	}
	item.Source = source.String
	item.SourceRef = sourceRef.String
	if t, err := parseTimeValue(createdAtRaw); err == nil {
		item.CreatedAt = t
	}
	if t, err := parseTimeValue(updatedAtRaw); err == nil {
		item.UpdatedAt = t
	}
	return &item, nil
}

func (r *catalogRepository) hydrate(ctx context.Context, items []models.CatalogItem) error {
	if len(items) == 0 {
		return nil
	}

	idxByID := make(map[string]int, len(items))
	placeholders := make([]string, len(items))
	args := make([]any, len(items))
	for i := range items {
		idxByID[items[i].ID] = i
		placeholders[i] = "?"
		args[i] = items[i].ID
	}
	inClause := "(" + strings.Join(placeholders, ",") + ")"

	// 1. Genres
	gRows, err := r.db.SQL().QueryContext(ctx, r.db.Rebind(`
		SELECT cig.catalog_item_id, g.name
		FROM catalog_item_genres cig
		JOIN genres g ON g.id = cig.genre_id
		WHERE cig.catalog_item_id IN `+inClause+`
		ORDER BY LOWER(g.name) ASC
	`), args...)
	if err != nil {
		return mapErr(r.db, err)
	}
	defer gRows.Close()
	for gRows.Next() {
		var cid, name string
		if err := gRows.Scan(&cid, &name); err != nil {
			return err
		}
		if idx, ok := idxByID[cid]; ok {
			items[idx].Genre = append(items[idx].Genre, name)
		}
	}
	if err := gRows.Err(); err != nil {
		return err
	}

	// 2. Cast members
	cRows, err := r.db.SQL().QueryContext(ctx, r.db.Rebind(`
		SELECT cic.catalog_item_id, cm.name
		FROM catalog_item_cast cic
		JOIN cast_members cm ON cm.id = cic.cast_member_id
		WHERE cic.catalog_item_id IN `+inClause+`
		ORDER BY LOWER(cm.name) ASC
	`), args...)
	if err != nil {
		return mapErr(r.db, err)
	}
	defer cRows.Close()
	for cRows.Next() {
		var cid, name string
		if err := cRows.Scan(&cid, &name); err != nil {
			return err
		}
		if idx, ok := idxByID[cid]; ok {
			items[idx].Cast = append(items[idx].Cast, name)
		}
	}
	if err := cRows.Err(); err != nil {
		return err
	}

	// 3. Episodes grouped into ordered seasons
	eRows, err := r.db.SQL().QueryContext(ctx, r.db.Rebind(`
		SELECT id, catalog_item_id, season_number, episode_number, title, duration_seconds,
		       file_path, thumbnail_path, status, skip_intro_display_message,
		       intro_start_time, intro_end_time, next_episode_time, created_at, updated_at
		FROM episodes
		WHERE catalog_item_id IN `+inClause+`
		ORDER BY catalog_item_id ASC, season_number ASC, episode_number ASC
	`), args...)
	if err != nil {
		return mapErr(r.db, err)
	}
	defer eRows.Close()

	for eRows.Next() {
		ep, cid, seasonNum, err := r.scanEpisodeRow(eRows)
		if err != nil {
			return err
		}
		idx, ok := idxByID[cid]
		if !ok {
			continue
		}
		seasons := items[idx].Seasons
		if len(seasons) == 0 || seasons[len(seasons)-1].SeasonNumber != seasonNum {
			items[idx].Seasons = append(seasons, models.Season{
				SeasonNumber: seasonNum,
				Episodes:     []models.Episode{ep},
			})
		} else {
			seasons[len(seasons)-1].Episodes = append(seasons[len(seasons)-1].Episodes, ep)
		}
	}
	return eRows.Err()
}

func (r *catalogRepository) scanEpisodeRow(row interface{ Scan(...any) error }) (models.Episode, string, int, error) {
	var (
		ep           models.Episode
		cid          string
		seasonNum    int
		title        sql.NullString
		duration     sql.NullFloat64
		filePath     sql.NullString
		thumbPath    sql.NullString
		skipMsg      sql.NullString
		introStart   sql.NullString
		introEnd     sql.NullString
		nextEp       sql.NullString
		createdAtRaw any
		updatedAtRaw any
	)
	err := row.Scan(
		&ep.ID, &cid, &seasonNum, &ep.EpisodeNumber, &title, &duration,
		&filePath, &thumbPath, &ep.Status, &skipMsg,
		&introStart, &introEnd, &nextEp, &createdAtRaw, &updatedAtRaw,
	)
	if err != nil {
		return models.Episode{}, "", 0, mapErr(r.db, err)
	}
	ep.Title = title.String
	ep.DurationSeconds = duration.Float64
	ep.FilePath = filePath.String
	ep.ThumbailPath = thumbPath.String
	ep.SkipIntroDisplayMessage = skipMsg.String
	ep.IntroStartTime = introStart.String
	ep.IntroEndTime = introEnd.String
	ep.NextEpisodeTime = nextEp.String
	if t, err := parseTimeValue(createdAtRaw); err == nil {
		ep.CreatedAt = t
	}
	if t, err := parseTimeValue(updatedAtRaw); err == nil {
		ep.UpdatedAt = t
	}
	return ep, cid, seasonNum, nil
}

func (r *catalogRepository) List(ctx context.Context) ([]models.CatalogItem, error) {
	rows, err := r.db.SQL().QueryContext(ctx, `SELECT `+catalogSelectCols+` FROM catalog_items ORDER BY created_at DESC`)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	items := make([]models.CatalogItem, 0)
	for rows.Next() {
		item, err := r.scanCatalogRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.hydrate(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *catalogRepository) ListByType(ctx context.Context, contentType string, limit, offset int) ([]models.CatalogItem, int64, error) {
	var total int64
	if err := r.db.SQL().QueryRowContext(ctx,
		r.db.Rebind(`SELECT COUNT(*) FROM catalog_items WHERE type = ?`),
		contentType,
	).Scan(&total); err != nil {
		return nil, 0, mapErr(r.db, err)
	}

	rows, err := r.db.SQL().QueryContext(ctx,
		r.db.Rebind(`SELECT `+catalogSelectCols+` FROM catalog_items WHERE type = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`),
		contentType, limit, offset,
	)
	if err != nil {
		return nil, 0, mapErr(r.db, err)
	}
	defer rows.Close()

	items := make([]models.CatalogItem, 0)
	for rows.Next() {
		item, err := r.scanCatalogRow(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := r.hydrate(ctx, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *catalogRepository) SearchByTitle(ctx context.Context, query string) ([]models.CatalogItem, error) {
	pattern := "%" + escapeLike(query) + "%"
	sqlQuery := `SELECT ` + catalogSelectCols + ` FROM catalog_items WHERE LOWER(title) LIKE LOWER(?) ESCAPE '\' ORDER BY created_at DESC`
	rows, err := r.db.SQL().QueryContext(ctx, r.db.Rebind(sqlQuery), pattern)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	items := make([]models.CatalogItem, 0)
	for rows.Next() {
		item, err := r.scanCatalogRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.hydrate(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *catalogRepository) GetByID(ctx context.Context, id string) (*models.CatalogItem, error) {
	if !isValidUUID(id) {
		return nil, ErrNotFound
	}
	row := r.db.SQL().QueryRowContext(ctx, r.db.Rebind(`SELECT `+catalogSelectCols+` FROM catalog_items WHERE id = ?`), id)
	item, err := r.scanCatalogRow(row)
	if err != nil {
		return nil, err
	}
	slice := []models.CatalogItem{*item}
	if err := r.hydrate(ctx, slice); err != nil {
		return nil, err
	}
	return &slice[0], nil
}

func (r *catalogRepository) GetSeasonEpisodes(ctx context.Context, catalogID string, seasonNumber int) ([]models.Episode, error) {
	if !isValidUUID(catalogID) {
		return nil, ErrNotFound
	}
	var exists int
	if err := r.db.SQL().QueryRowContext(ctx, r.db.Rebind(`SELECT 1 FROM catalog_items WHERE id = ?`), catalogID).Scan(&exists); err != nil {
		return nil, mapErr(r.db, err)
	}

	rows, err := r.db.SQL().QueryContext(ctx, r.db.Rebind(`
		SELECT id, catalog_item_id, season_number, episode_number, title, duration_seconds,
		       file_path, thumbnail_path, status, skip_intro_display_message,
		       intro_start_time, intro_end_time, next_episode_time, created_at, updated_at
		FROM episodes
		WHERE catalog_item_id = ? AND season_number = ?
		ORDER BY episode_number ASC
	`), catalogID, seasonNumber)
	if err != nil {
		return nil, mapErr(r.db, err)
	}
	defer rows.Close()

	eps := make([]models.Episode, 0)
	for rows.Next() {
		ep, _, _, err := r.scanEpisodeRow(rows)
		if err != nil {
			return nil, err
		}
		eps = append(eps, ep)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(eps) == 0 {
		return nil, ErrNotFound
	}
	return eps, nil
}

func (r *catalogRepository) Create(ctx context.Context, item *models.CatalogItem) error {
	now := time.Now().UTC()
	if item.ID == "" {
		item.ID = NewID()
	}
	item.UUID = item.ID
	if item.Status == "" {
		item.Status = "In-Progress"
	}
	if item.Source == "" {
		item.Source = "http"
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = item.CreatedAt
	}

	tx, err := r.db.SQL().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var defaultNextOffset sql.NullInt64
	if item.DefaultNextEpisodeOffsetSeconds != nil {
		defaultNextOffset = sql.NullInt64{Int64: int64(*item.DefaultNextEpisodeOffsetSeconds), Valid: true}
	}

	_, err = tx.ExecContext(ctx, r.db.Rebind(`
		INSERT INTO catalog_items (
			id, title, type, release_year, rating, maturity_rating, description, bg_image, status,
			file_path, duration_seconds, skip_intro_display_message, intro_start_time, intro_end_time,
			default_next_episode_offset_seconds, source, source_ref, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`),
		item.ID, item.Title, item.Type, nullInt(item.ReleaseYear), nullFloat(item.Rating),
		nullString(item.MaturityRating), nullString(item.Description), nullString(item.BGImage),
		item.Status, nullString(item.FilePath), nullFloat(item.DurationSeconds),
		nullString(item.SkipIntroDisplayMessage), nullString(item.IntroStartTime),
		nullString(item.IntroEndTime), defaultNextOffset,
		item.Source, nullString(item.SourceRef),
		r.db.Timestamp(item.CreatedAt), r.db.Timestamp(item.UpdatedAt),
	)
	if err != nil {
		return mapErr(r.db, err)
	}

	for _, gName := range item.Genre {
		name := strings.TrimSpace(gName)
		if name == "" {
			continue
		}
		var genreID string
		err := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT id FROM genres WHERE LOWER(name) = LOWER(?)`), name).Scan(&genreID)
		if err == sql.ErrNoRows {
			genreID = NewID()
			if _, err := tx.ExecContext(ctx, r.db.Rebind(`
				INSERT INTO genres (id, name, created_at, updated_at) VALUES (?, ?, ?, ?)
			`), genreID, name, r.db.Timestamp(now), r.db.Timestamp(now)); err != nil {
				return mapErr(r.db, err)
			}
		} else if err != nil {
			return mapErr(r.db, err)
		}
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			INSERT INTO catalog_item_genres (catalog_item_id, genre_id) VALUES (?, ?)
			ON CONFLICT (catalog_item_id, genre_id) DO NOTHING
		`), item.ID, genreID); err != nil {
			return mapErr(r.db, err)
		}
	}

	for _, cName := range item.Cast {
		name := strings.TrimSpace(cName)
		if name == "" {
			continue
		}
		var castID string
		err := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT id FROM cast_members WHERE LOWER(name) = LOWER(?) LIMIT 1`), name).Scan(&castID)
		if err == sql.ErrNoRows {
			castID = NewID()
			if _, err := tx.ExecContext(ctx, r.db.Rebind(`
				INSERT INTO cast_members (id, name, created_at, updated_at) VALUES (?, ?, ?, ?)
			`), castID, name, r.db.Timestamp(now), r.db.Timestamp(now)); err != nil {
				return mapErr(r.db, err)
			}
		} else if err != nil {
			return mapErr(r.db, err)
		}
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			INSERT INTO catalog_item_cast (catalog_item_id, cast_member_id) VALUES (?, ?)
			ON CONFLICT (catalog_item_id, cast_member_id) DO NOTHING
		`), item.ID, castID); err != nil {
			return mapErr(r.db, err)
		}
	}

	for si := range item.Seasons {
		s := &item.Seasons[si]
		for ei := range s.Episodes {
			ep := &s.Episodes[ei]
			if ep.ID == "" {
				ep.ID = NewID()
			}
			if ep.Status == "" {
				ep.Status = "In-Progress"
			}
			if ep.CreatedAt.IsZero() {
				ep.CreatedAt = now
			}
			if ep.UpdatedAt.IsZero() {
				ep.UpdatedAt = ep.CreatedAt
			}
			if _, err := tx.ExecContext(ctx, r.db.Rebind(`
				INSERT INTO episodes (
					id, catalog_item_id, season_number, episode_number, title, duration_seconds,
					file_path, thumbnail_path, status, skip_intro_display_message,
					intro_start_time, intro_end_time, next_episode_time, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`),
				ep.ID, item.ID, s.SeasonNumber, ep.EpisodeNumber,
				nullString(ep.Title), nullFloat(ep.DurationSeconds),
				nullString(ep.FilePath), nullString(ep.ThumbailPath), ep.Status,
				nullString(ep.SkipIntroDisplayMessage), nullString(ep.IntroStartTime),
				nullString(ep.IntroEndTime), nullString(ep.NextEpisodeTime),
				r.db.Timestamp(ep.CreatedAt), r.db.Timestamp(ep.UpdatedAt),
			); err != nil {
				return mapErr(r.db, err)
			}
		}
	}

	return tx.Commit()
}

func (r *catalogRepository) AddEpisode(ctx context.Context, catalogID string, seasonNumber int, ep models.Episode) error {
	if !isValidUUID(catalogID) {
		return ErrNotFound
	}
	now := time.Now().UTC()
	if ep.ID == "" {
		ep.ID = NewID()
	}
	if ep.Status == "" {
		ep.Status = "In-Progress"
	}

	tx, err := r.db.SQL().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT 1 FROM catalog_items WHERE id = ?`), catalogID).Scan(&exists); err != nil {
		return mapErr(r.db, err)
	}

	_, err = tx.ExecContext(ctx, r.db.Rebind(`
		INSERT INTO episodes (
			id, catalog_item_id, season_number, episode_number, title, duration_seconds,
			file_path, thumbnail_path, status, skip_intro_display_message,
			intro_start_time, intro_end_time, next_episode_time, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`),
		ep.ID, catalogID, seasonNumber, ep.EpisodeNumber,
		nullString(ep.Title), nullFloat(ep.DurationSeconds),
		nullString(ep.FilePath), nullString(ep.ThumbailPath), ep.Status,
		nullString(ep.SkipIntroDisplayMessage), nullString(ep.IntroStartTime),
		nullString(ep.IntroEndTime), nullString(ep.NextEpisodeTime),
		r.db.Timestamp(now), r.db.Timestamp(now),
	)
	if err != nil {
		return mapErr(r.db, err)
	}

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`UPDATE catalog_items SET updated_at = ? WHERE id = ?`), r.db.Timestamp(now), catalogID); err != nil {
		return mapErr(r.db, err)
	}

	return tx.Commit()
}

func (r *catalogRepository) UpdateEpisodeMetadata(ctx context.Context, catalogID string, seasonNumber, episodeNumber int, patch EpisodePatch) error {
	if !isValidUUID(catalogID) {
		return ErrNotFound
	}
	now := time.Now().UTC()
	sets := []string{"updated_at = ?"}
	args := []any{r.db.Timestamp(now)}

	if patch.Title != nil {
		sets = append(sets, "title = ?")
		args = append(args, *patch.Title)
	}
	if patch.SkipIntroDisplayMessage != nil {
		sets = append(sets, "skip_intro_display_message = ?")
		args = append(args, *patch.SkipIntroDisplayMessage)
	}
	if patch.IntroStartTime != nil {
		sets = append(sets, "intro_start_time = ?")
		args = append(args, *patch.IntroStartTime)
	}
	if patch.IntroEndTime != nil {
		sets = append(sets, "intro_end_time = ?")
		args = append(args, *patch.IntroEndTime)
	}
	if patch.NextEpisodeTime != nil {
		sets = append(sets, "next_episode_time = ?")
		args = append(args, *patch.NextEpisodeTime)
	}

	args = append(args, catalogID, seasonNumber, episodeNumber)
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE episodes SET `+strings.Join(sets, ", ")+` WHERE catalog_item_id = ? AND season_number = ? AND episode_number = ?`),
		args...,
	)
	if err != nil {
		return mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	_, _ = r.db.SQL().ExecContext(ctx, r.db.Rebind(`UPDATE catalog_items SET updated_at = ? WHERE id = ?`), r.db.Timestamp(now), catalogID)
	return nil
}

func (r *catalogRepository) MarkMovieReady(ctx context.Context, catalogID, filePath, thumbnailPath string, durationSeconds float64) error {
	if !isValidUUID(catalogID) {
		return ErrNotFound
	}
	now := time.Now().UTC()
	sets := []string{"status = 'Ready'", "file_path = ?", "updated_at = ?"}
	args := []any{filePath, r.db.Timestamp(now)}

	if durationSeconds > 0 {
		sets = append(sets, "duration_seconds = ?")
		args = append(args, durationSeconds)
	}
	if thumbnailPath != "" {
		sets = append(sets, "bg_image = CASE WHEN bg_image IS NULL OR bg_image = '' THEN ? ELSE bg_image END")
		args = append(args, thumbnailPath)
	}

	args = append(args, catalogID)
	res, err := r.db.SQL().ExecContext(ctx,
		r.db.Rebind(`UPDATE catalog_items SET `+strings.Join(sets, ", ")+` WHERE id = ?`),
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

func (r *catalogRepository) MarkEpisodeReady(ctx context.Context, catalogID string, seasonNumber, episodeNumber int, filePath, thumbnailPath string, durationSeconds float64) error {
	if !isValidUUID(catalogID) {
		return ErrNotFound
	}
	now := time.Now().UTC()

	tx, err := r.db.SQL().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	epSets := []string{"status = 'Ready'", "file_path = ?", "thumbnail_path = ?", "updated_at = ?"}
	epArgs := []any{filePath, nullString(thumbnailPath), r.db.Timestamp(now)}
	if durationSeconds > 0 {
		epSets = append(epSets, "duration_seconds = ?")
		epArgs = append(epArgs, durationSeconds)
	}
	epArgs = append(epArgs, catalogID, seasonNumber, episodeNumber)

	res, err := tx.ExecContext(ctx,
		r.db.Rebind(`UPDATE episodes SET `+strings.Join(epSets, ", ")+` WHERE catalog_item_id = ? AND season_number = ? AND episode_number = ?`),
		epArgs...,
	)
	if err != nil {
		return mapErr(r.db, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}

	itemSets := []string{"status = 'Ready'", "updated_at = ?"}
	itemArgs := []any{r.db.Timestamp(now)}
	if thumbnailPath != "" {
		itemSets = append(itemSets, "bg_image = CASE WHEN bg_image IS NULL OR bg_image = '' THEN ? ELSE bg_image END")
		itemArgs = append(itemArgs, thumbnailPath)
	}
	itemArgs = append(itemArgs, catalogID)

	if _, err := tx.ExecContext(ctx,
		r.db.Rebind(`UPDATE catalog_items SET `+strings.Join(itemSets, ", ")+` WHERE id = ?`),
		itemArgs...,
	); err != nil {
		return mapErr(r.db, err)
	}

	return tx.Commit()
}
