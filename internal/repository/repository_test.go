package repository_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/repository"
)

func TestSQLiteRepositories(t *testing.T) {
	runConformance(t, func(t *testing.T) (*database.DB, *repository.Repositories) {
		t.Helper()
		db, err := database.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "test.db"))
		if err != nil {
			t.Fatalf("database.OpenSQLite: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db, repository.New(db)
	})
}

func TestPostgresRepositories(t *testing.T) {
	dsn := os.Getenv("POSTGRES_TEST_URL")
	if dsn == "" {
		t.Skip("POSTGRES_TEST_URL not set; skipping PostgreSQL repository tests")
	}

	runConformance(t, func(t *testing.T) (*database.DB, *repository.Repositories) {
		t.Helper()
		db, err := database.OpenPostgres(context.Background(), dsn)
		if err != nil {
			t.Fatalf("database.OpenPostgres: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db, repository.New(db)
	})
}

func runConformance(t *testing.T, open func(t *testing.T) (*database.DB, *repository.Repositories)) {
	t.Run("Ping", func(t *testing.T) {
		db, _ := open(t)
		if err := db.Ping(context.Background()); err != nil {
			t.Fatalf("Ping() error = %v", err)
		}
	})

	t.Run("UsersAndViewersLifecycle", func(t *testing.T) {
		_, repos := open(t)
		ctx := context.Background()

		uid := repository.NewID()
		user := &models.User{
			ID:         uid,
			UUID:       uid,
			Username:   "Alice",
			Email:      "Alice@Example.com",
			Password:   "hashed-pw",
			Role:       "admin",
			Privileges: []string{"read", "write", "admin"},
			Profile: &models.Profile{
				FirstName: "Alice",
				Address:   models.Address{City: "Madrid"},
			},
		}
		defaultViewer := &models.Viewer{
			Name:     "Alice",
			Color:    "#1890ff",
			UserUUID: uid,
		}

		if err := repos.Users.CreateWithDefaultViewer(ctx, user, defaultViewer); err != nil {
			t.Fatalf("CreateWithDefaultViewer: %v", err)
		}

		// Case-insensitive duplicate detection
		dup := &models.User{Username: "alice", Email: "other@example.com", Password: "x"}
		if err := repos.Users.CreateWithDefaultViewer(ctx, dup, nil); !errors.Is(err, repository.ErrConflict) {
			t.Fatalf("duplicate username err = %v, want ErrConflict", err)
		}
		exists, err := repos.Users.ExistsByUsernameOrEmail(ctx, "nobody", "ALICE@example.com")
		if err != nil || !exists {
			t.Fatalf("ExistsByUsernameOrEmail = (%v, %v), want (true, nil)", exists, err)
		}

		got, err := repos.Users.GetByID(ctx, uid)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.Username != "Alice" || got.Profile == nil || got.Profile.Address.City != "Madrid" {
			t.Fatalf("unexpected user loaded: %+v", got)
		}

		byName, err := repos.Users.GetByUsername(ctx, "ALICE")
		if err != nil || byName.ID != uid {
			t.Fatalf("GetByUsername = (%+v, %v), want ID %s", byName, err, uid)
		}

		if _, err := repos.Users.GetByID(ctx, "not-a-uuid"); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("GetByID(invalid) err = %v, want ErrNotFound", err)
		}

		newRole := "user"
		if err := repos.Users.Update(ctx, uid, repository.UserPatch{Role: &newRole}); err != nil {
			t.Fatalf("Update user: %v", err)
		}
		updated, _ := repos.Users.GetByID(ctx, uid)
		if updated.Role != "user" {
			t.Fatalf("updated role = %q, want user", updated.Role)
		}

		viewers, err := repos.Viewers.ListByUser(ctx, uid)
		if err != nil || len(viewers) != 1 {
			t.Fatalf("ListByUser = (%d, %v), want 1 default viewer", len(viewers), err)
		}

		kids := &models.Viewer{Name: "Kids", Color: "#52c41a", UsePin: true, Pin: "hashed-pin", UserUUID: uid}
		if err := repos.Viewers.Create(ctx, kids); err != nil {
			t.Fatalf("Create viewer: %v", err)
		}

		if _, err := repos.Viewers.GetByIDAndUser(ctx, kids.ID, repository.NewID()); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("cross-user GetByIDAndUser err = %v, want ErrNotFound", err)
		}

		newName := "Kids Profile"
		if err := repos.Viewers.Update(ctx, kids.ID, uid, repository.ViewerPatch{Name: &newName}); err != nil {
			t.Fatalf("Update viewer: %v", err)
		}
		gotKids, err := repos.Viewers.GetByIDAndUser(ctx, kids.ID, uid)
		if err != nil || gotKids.Name != newName {
			t.Fatalf("GetByIDAndUser = (%+v, %v), want Name=%q", gotKids, err, newName)
		}

		// Cascade delete of viewers when user is deleted
		if err := repos.Users.Delete(ctx, uid); err != nil {
			t.Fatalf("Delete user: %v", err)
		}
		after, err := repos.Viewers.ListByUser(ctx, uid)
		if err != nil || len(after) != 0 {
			t.Fatalf("expected cascade delete of viewers, got %d (err=%v)", len(after), err)
		}
	})

	t.Run("TokenBlacklistAndPurge", func(t *testing.T) {
		_, repos := open(t)
		ctx := context.Background()
		now := time.Now().UTC()

		expired := models.BlacklistedToken{JTI: "jti-old", CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}
		active := models.BlacklistedToken{JTI: "jti-new", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}

		if err := repos.Tokens.Blacklist(ctx, expired); err != nil {
			t.Fatalf("Blacklist expired: %v", err)
		}
		if err := repos.Tokens.Blacklist(ctx, active); err != nil {
			t.Fatalf("Blacklist active: %v", err)
		}
		if err := repos.Tokens.Blacklist(ctx, active); err != nil {
			t.Fatalf("Blacklist duplicate: %v", err)
		}

		revoked, err := repos.Tokens.IsBlacklisted(ctx, "jti-new")
		if err != nil || !revoked {
			t.Fatalf("IsBlacklisted(jti-new) = (%v, %v), want (true, nil)", revoked, err)
		}

		purged, err := repos.Tokens.PurgeExpired(ctx, now)
		if err != nil || purged != 1 {
			t.Fatalf("PurgeExpired = (%d, %v), want (1, nil)", purged, err)
		}
		if oldStill, _ := repos.Tokens.IsBlacklisted(ctx, "jti-old"); oldStill {
			t.Fatalf("jti-old should have been purged")
		}
		if newStill, _ := repos.Tokens.IsBlacklisted(ctx, "jti-new"); !newStill {
			t.Fatalf("jti-new should still be blacklisted")
		}
	})

	t.Run("DefaultSeeds", func(t *testing.T) {
		_, repos := open(t)
		ctx := context.Background()

		genres, err := repos.Genres.List(ctx)
		if err != nil {
			t.Fatalf("List genres: %v", err)
		}
		if len(genres) < 18 {
			t.Fatalf("seeded genres = %d, want at least 18", len(genres))
		}
		foundSciFi := false
		for _, g := range genres {
			if g.Genre == "Sci-Fi" {
				foundSciFi = true
				break
			}
		}
		if !foundSciFi {
			t.Fatalf("expected seeded genre Sci-Fi")
		}

		cast, err := repos.Cast.List(ctx)
		if err != nil {
			t.Fatalf("List cast: %v", err)
		}
		if len(cast) < 25 {
			t.Fatalf("seeded cast = %d, want at least 25", len(cast))
		}
		foundPattinson := false
		for _, cm := range cast {
			if cm.Name == "Robert Pattinson" && cm.BirthDate == "1986-05-13" && cm.Gender == "male" {
				foundPattinson = true
				break
			}
		}
		if !foundPattinson {
			t.Fatalf("expected seeded cast member Robert Pattinson")
		}
	})

	t.Run("GenresAndCastCRUD", func(t *testing.T) {
		_, repos := open(t)
		ctx := context.Background()

		g := &models.Genre{Genre: "Cyberpunk"}
		if err := repos.Genres.Create(ctx, g); err != nil {
			t.Fatalf("Create genre: %v", err)
		}
		if err := repos.Genres.Create(ctx, &models.Genre{Genre: "cyberpunk"}); !errors.Is(err, repository.ErrConflict) {
			t.Fatalf("duplicate genre err = %v, want ErrConflict", err)
		}
		if err := repos.Genres.Update(ctx, g.ID, "Noir Cyberpunk"); err != nil {
			t.Fatalf("Update genre: %v", err)
		}
		gotG, err := repos.Genres.GetByID(ctx, g.ID)
		if err != nil || gotG.Genre != "Noir Cyberpunk" {
			t.Fatalf("GetByID genre = (%+v, %v)", gotG, err)
		}
		if err := repos.Genres.Delete(ctx, g.ID); err != nil {
			t.Fatalf("Delete genre: %v", err)
		}

		cm := &models.Cast{Name: "Carrie-Anne Moss", BirthDate: "1967-08-21", Nationality: "Canadian", Gender: "female"}
		if err := repos.Cast.Create(ctx, cm); err != nil {
			t.Fatalf("Create cast: %v", err)
		}
		newNat := "Canadian-American"
		if err := repos.Cast.Update(ctx, cm.ID, repository.CastPatch{Nationality: &newNat}); err != nil {
			t.Fatalf("Update cast: %v", err)
		}
		gotCM, err := repos.Cast.GetByID(ctx, cm.ID)
		if err != nil || gotCM.Nationality != newNat {
			t.Fatalf("GetByID cast = (%+v, %v)", gotCM, err)
		}
		if err := repos.Cast.Delete(ctx, cm.ID); err != nil {
			t.Fatalf("Delete cast: %v", err)
		}
	})

	t.Run("CatalogMoviesAndShows", func(t *testing.T) {
		_, repos := open(t)
		ctx := context.Background()

		movie := &models.CatalogItem{
			Title:       "The Matrix",
			Type:        "movie",
			ReleaseYear: 1999,
			Rating:      8.7,
			Genre:       []string{"Action", "Sci-Fi"},
			Cast:        []string{"Keanu Reeves", "Carrie-Anne Moss"},
			Status:      "In-Progress",
		}
		if err := repos.Catalog.Create(ctx, movie); err != nil {
			t.Fatalf("Create movie: %v", err)
		}

		if err := repos.Catalog.MarkMovieReady(ctx, movie.ID, "movies/the_matrix/index.m3u8", "movies/the_matrix/thumb.jpg", 8160); err != nil {
			t.Fatalf("MarkMovieReady: %v", err)
		}
		gotMovie, err := repos.Catalog.GetByID(ctx, movie.ID)
		if err != nil {
			t.Fatalf("GetByID movie: %v", err)
		}
		if gotMovie.Status != "Ready" || gotMovie.BGImage != "movies/the_matrix/thumb.jpg" || gotMovie.DurationSeconds != 8160 {
			t.Fatalf("unexpected movie after MarkMovieReady: %+v", gotMovie)
		}
		if len(gotMovie.Genre) != 2 || len(gotMovie.Cast) != 2 {
			t.Fatalf("expected hydrated genres/cast, got genre=%v cast=%v", gotMovie.Genre, gotMovie.Cast)
		}

		if err := repos.Catalog.MarkMovieReady(ctx, movie.ID, "movies/the_matrix/master.m3u8", "movies/the_matrix/other.jpg", 8165); err != nil {
			t.Fatalf("MarkMovieReady second: %v", err)
		}
		gotMovie, _ = repos.Catalog.GetByID(ctx, movie.ID)
		if gotMovie.BGImage != "movies/the_matrix/thumb.jpg" {
			t.Fatalf("MarkMovieReady overwrote existing bg_image: got %q", gotMovie.BGImage)
		}

		// TV show with episodes and show-level default next-episode offset
		defaultOffset := 90
		show := &models.CatalogItem{
			Title:                           "Dark",
			Type:                            "tvshow",
			Genre:                           []string{"Sci-Fi", "Thriller"},
			BGImage:                         "tvshows/dark/poster.jpg",
			DefaultNextEpisodeOffsetSeconds: &defaultOffset,
			Seasons: []models.Season{{
				SeasonNumber: 1,
				Episodes: []models.Episode{{
					EpisodeNumber: 2,
					Title:         "Lies",
					Status:        "In-Progress",
				}},
			}},
		}
		if err := repos.Catalog.Create(ctx, show); err != nil {
			t.Fatalf("Create show: %v", err)
		}

		if err := repos.Catalog.AddEpisode(ctx, show.ID, 1, models.Episode{EpisodeNumber: 1, Title: "Secrets"}); err != nil {
			t.Fatalf("AddEpisode S1E1: %v", err)
		}
		if err := repos.Catalog.AddEpisode(ctx, show.ID, 2, models.Episode{EpisodeNumber: 1, Title: "Beginnings"}); err != nil {
			t.Fatalf("AddEpisode S2E1: %v", err)
		}
		if err := repos.Catalog.AddEpisode(ctx, show.ID, 1, models.Episode{EpisodeNumber: 1, Title: "Dup"}); !errors.Is(err, repository.ErrConflict) {
			t.Fatalf("duplicate episode err = %v, want ErrConflict", err)
		}

		s1, err := repos.Catalog.GetSeasonEpisodes(ctx, show.ID, 1)
		if err != nil {
			t.Fatalf("GetSeasonEpisodes: %v", err)
		}
		if len(s1) != 2 || s1[0].EpisodeNumber != 1 || s1[1].EpisodeNumber != 2 {
			t.Fatalf("season 1 ordering wrong: %+v", s1)
		}

		introStart := "00:01:10"
		if err := repos.Catalog.UpdateEpisodeMetadata(ctx, show.ID, 1, 1, repository.EpisodePatch{IntroStartTime: &introStart}); err != nil {
			t.Fatalf("UpdateEpisodeMetadata: %v", err)
		}

		if err := repos.Catalog.MarkEpisodeReady(ctx, show.ID, 1, 1, "tvshows/dark/S01/E01/index.m3u8", "tvshows/dark/S01/E01/thumb.jpg", 3100); err != nil {
			t.Fatalf("MarkEpisodeReady: %v", err)
		}

		gotShow, err := repos.Catalog.GetByID(ctx, show.ID)
		if err != nil {
			t.Fatalf("GetByID show: %v", err)
		}
		if gotShow.Status != "Ready" || gotShow.BGImage != "tvshows/dark/poster.jpg" {
			t.Fatalf("unexpected show status/poster: status=%q bg=%q", gotShow.Status, gotShow.BGImage)
		}
		if gotShow.DefaultNextEpisodeOffsetSeconds == nil || *gotShow.DefaultNextEpisodeOffsetSeconds != 90 {
			t.Fatalf("DefaultNextEpisodeOffsetSeconds = %v, want 90", gotShow.DefaultNextEpisodeOffsetSeconds)
		}
		if gotMovie.DefaultNextEpisodeOffsetSeconds != nil {
			t.Fatalf("movie DefaultNextEpisodeOffsetSeconds = %v, want nil", gotMovie.DefaultNextEpisodeOffsetSeconds)
		}
		if len(gotShow.Seasons) != 2 || gotShow.Seasons[0].Episodes[0].IntroStartTime != "00:01:10" || gotShow.Seasons[0].Episodes[0].Status != "Ready" {
			t.Fatalf("unexpected show seasons after updates: %+v", gotShow.Seasons)
		}

		movies, total, err := repos.Catalog.ListByType(ctx, "movie", 10, 0)
		if err != nil || total != 1 || len(movies) != 1 {
			t.Fatalf("ListByType(movie) = (%d, total=%d, err=%v)", len(movies), total, err)
		}
		found, err := repos.Catalog.SearchByTitle(ctx, "matrix")
		if err != nil || len(found) != 1 || found[0].ID != movie.ID {
			t.Fatalf("SearchByTitle(matrix) = (%+v, %v)", found, err)
		}
	})

	t.Run("ConversionJobsLifecycle", func(t *testing.T) {
		db, repos := open(t)
		ctx := context.Background()

		movie := &models.CatalogItem{Title: "Job Movie " + repository.NewID(), Type: "movie", Status: "In-Progress"}
		if err := repos.Catalog.Create(ctx, movie); err != nil {
			t.Fatalf("Create movie: %v", err)
		}
		show := &models.CatalogItem{Title: "Job Show " + repository.NewID(), Type: "tvshow", Status: "In-Progress"}
		if err := repos.Catalog.Create(ctx, show); err != nil {
			t.Fatalf("Create show: %v", err)
		}

		base := time.Now().UTC().Add(-10 * time.Minute)
		job1 := &models.ConversionJob{
			CatalogItemID: movie.ID,
			ContentType:   "movie",
			InputPath:     "/uploads/movie.mkv",
			OutputDir:     "movies/job_movie",
			OutputName:    "index.m3u8",
			QueuedAt:      base,
		}
		if err := repos.ConversionJobs.Enqueue(ctx, job1); err != nil {
			t.Fatalf("Enqueue job1: %v", err)
		}

		s1, e2 := 1, 2
		job2 := &models.ConversionJob{
			CatalogItemID: show.ID,
			SeasonNumber:  &s1,
			EpisodeNumber: &e2,
			ContentType:   "tvshow",
			InputPath:     "/uploads/s01e02.mkv",
			OutputDir:     "tvshows/job_show/S01/E02",
			OutputName:    "index.m3u8",
			MaxAttempts:   2,
			Source:        "telegram",
			QueuedAt:      base.Add(time.Minute),
		}
		if err := repos.ConversionJobs.Enqueue(ctx, job2); err != nil {
			t.Fatalf("Enqueue job2: %v", err)
		}

		job3 := &models.ConversionJob{
			CatalogItemID: movie.ID,
			ContentType:   "movie",
			InputPath:     "/uploads/cancel.mkv",
			OutputDir:     "movies/cancel",
			OutputName:    "index.m3u8",
			QueuedAt:      base.Add(2 * time.Minute),
		}
		if err := repos.ConversionJobs.Enqueue(ctx, job3); err != nil {
			t.Fatalf("Enqueue job3: %v", err)
		}

		if _, err := repos.ConversionJobs.GetByID(ctx, "not-a-uuid"); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("GetByID(invalid) err = %v, want ErrNotFound", err)
		}

		pending, err := repos.ConversionJobs.List(ctx, models.ConversionJobStatusPending)
		if err != nil || len(pending) < 3 {
			t.Fatalf("List(pending) = (%d, %v), want at least 3", len(pending), err)
		}
		byShow, err := repos.ConversionJobs.ListByCatalogItem(ctx, show.ID)
		if err != nil || len(byShow) != 1 || byShow[0].SeasonNumber == nil || *byShow[0].SeasonNumber != 1 || byShow[0].EpisodeNumber == nil || *byShow[0].EpisodeNumber != 2 {
			t.Fatalf("ListByCatalogItem(show) = (%+v, %v)", byShow, err)
		}

		// FIFO claim: job1 first
		claimed1, err := repos.ConversionJobs.ClaimNext(ctx, "worker-a")
		if err != nil {
			t.Fatalf("ClaimNext #1: %v", err)
		}
		if claimed1.ID != job1.ID || claimed1.Status != models.ConversionJobStatusProcessing || claimed1.WorkerID != "worker-a" || claimed1.Attempts != 1 || claimed1.ClaimedAt == nil {
			t.Fatalf("unexpected claimed1: %+v", claimed1)
		}

		if err := repos.ConversionJobs.UpdateProgress(ctx, job1.ID, 42.5); err != nil {
			t.Fatalf("UpdateProgress: %v", err)
		}
		got1, err := repos.ConversionJobs.GetByID(ctx, job1.ID)
		if err != nil || got1.ProgressPercent != 42.5 {
			t.Fatalf("GetByID after UpdateProgress = (%+v, %v)", got1, err)
		}

		if err := repos.ConversionJobs.MarkCompleted(ctx, job1.ID, 7200, "movies/job_movie/thumb.jpg"); err != nil {
			t.Fatalf("MarkCompleted: %v", err)
		}
		got1, err = repos.ConversionJobs.GetByID(ctx, job1.ID)
		if err != nil || got1.Status != models.ConversionJobStatusCompleted || got1.ProgressPercent != 100 || got1.DurationSeconds != 7200 || got1.ThumbnailPath != "movies/job_movie/thumb.jpg" || got1.CompletedAt == nil {
			t.Fatalf("unexpected job1 after MarkCompleted: %+v (err=%v)", got1, err)
		}

		// Claim job2 and exercise retry until max_attempts (2) exhausted
		claimed2, err := repos.ConversionJobs.ClaimNext(ctx, "worker-b")
		if err != nil || claimed2.ID != job2.ID || claimed2.Attempts != 1 {
			t.Fatalf("ClaimNext #2 = (%+v, %v), want job2 attempts=1", claimed2, err)
		}
		requeued, err := repos.ConversionJobs.Retry(ctx, job2.ID, "transient ffmpeg error")
		if err != nil || !requeued {
			t.Fatalf("Retry #1 = (%v, %v), want (true, nil)", requeued, err)
		}
		got2, _ := repos.ConversionJobs.GetByID(ctx, job2.ID)
		if got2.Status != models.ConversionJobStatusPending || got2.WorkerID != "" || got2.ClaimedAt != nil || got2.LastError != "transient ffmpeg error" {
			t.Fatalf("unexpected job2 after requeue: %+v", got2)
		}

		// Cancel job3 before claiming job2 again so job2 is next pending
		if err := repos.ConversionJobs.Cancel(ctx, job3.ID); err != nil {
			t.Fatalf("Cancel job3: %v", err)
		}
		if err := repos.ConversionJobs.Cancel(ctx, job1.ID); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("Cancel completed job1 err = %v, want ErrNotFound", err)
		}

		claimed2Again, err := repos.ConversionJobs.ClaimNext(ctx, "worker-c")
		if err != nil || claimed2Again.ID != job2.ID || claimed2Again.Attempts != 2 {
			t.Fatalf("ClaimNext #3 = (%+v, %v), want job2 attempts=2", claimed2Again, err)
		}
		requeued, err = repos.ConversionJobs.Retry(ctx, job2.ID, "permanent codec error")
		if err != nil || requeued {
			t.Fatalf("Retry #2 = (%v, %v), want (false, nil)", requeued, err)
		}
		got2, _ = repos.ConversionJobs.GetByID(ctx, job2.ID)
		if got2.Status != models.ConversionJobStatusFailed || got2.CompletedAt == nil || got2.LastError != "permanent codec error" {
			t.Fatalf("unexpected job2 after terminal retry: %+v", got2)
		}

		// No more pending jobs
		if _, err := repos.ConversionJobs.ClaimNext(ctx, "worker-d"); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("ClaimNext(empty) err = %v, want ErrNotFound", err)
		}

		// ResetOrphaned: enqueue a processing job with old claimed_at and a fresh one
		oldClaim := time.Now().UTC().Add(-2 * time.Hour)
		freshClaim := time.Now().UTC()
		orphanJob := &models.ConversionJob{
			CatalogItemID: movie.ID,
			ContentType:   "movie",
			InputPath:     "/uploads/orphan.mkv",
			OutputDir:     "movies/orphan",
			OutputName:    "index.m3u8",
			Status:        models.ConversionJobStatusProcessing,
			WorkerID:      "dead-worker",
			ClaimedAt:     &oldClaim,
			ProgressPercent: 55,
		}
		freshJob := &models.ConversionJob{
			CatalogItemID: movie.ID,
			ContentType:   "movie",
			InputPath:     "/uploads/fresh.mkv",
			OutputDir:     "movies/fresh",
			OutputName:    "index.m3u8",
			Status:        models.ConversionJobStatusProcessing,
			WorkerID:      "live-worker",
			ClaimedAt:     &freshClaim,
		}
		if err := repos.ConversionJobs.Enqueue(ctx, orphanJob); err != nil {
			t.Fatalf("Enqueue orphanJob: %v", err)
		}
		if err := repos.ConversionJobs.Enqueue(ctx, freshJob); err != nil {
			t.Fatalf("Enqueue freshJob: %v", err)
		}

		resetCount, err := repos.ConversionJobs.ResetOrphaned(ctx, time.Now().UTC().Add(-time.Hour))
		if err != nil || resetCount != 1 {
			t.Fatalf("ResetOrphaned(cutoff) = (%d, %v), want (1, nil)", resetCount, err)
		}
		gotOrphan, _ := repos.ConversionJobs.GetByID(ctx, orphanJob.ID)
		gotFresh, _ := repos.ConversionJobs.GetByID(ctx, freshJob.ID)
		if gotOrphan.Status != models.ConversionJobStatusPending || gotOrphan.WorkerID != "" || gotOrphan.ProgressPercent != 0 {
			t.Fatalf("unexpected orphanJob after reset: %+v", gotOrphan)
		}
		if gotFresh.Status != models.ConversionJobStatusProcessing {
			t.Fatalf("freshJob should remain processing, got %q", gotFresh.Status)
		}

		// MarkFailed directly
		if err := repos.ConversionJobs.MarkFailed(ctx, freshJob.ID, "boom"); err != nil {
			t.Fatalf("MarkFailed: %v", err)
		}
		gotFresh, _ = repos.ConversionJobs.GetByID(ctx, freshJob.ID)
		if gotFresh.Status != models.ConversionJobStatusFailed || gotFresh.LastError != "boom" || gotFresh.CompletedAt == nil {
			t.Fatalf("unexpected freshJob after MarkFailed: %+v", gotFresh)
		}

		// DeleteFinished removes completed/failed/cancelled older than future cutoff, keeping pending orphanJob
		deleted, err := repos.ConversionJobs.DeleteFinished(ctx, time.Now().UTC().Add(time.Minute))
		if err != nil || deleted < 4 {
			t.Fatalf("DeleteFinished = (%d, %v), want at least 4", deleted, err)
		}
		if _, err := repos.ConversionJobs.GetByID(ctx, orphanJob.ID); err != nil {
			t.Fatalf("pending orphanJob should survive DeleteFinished: %v", err)
		}

		// Cascade delete when catalog_items row is removed
		if _, err := db.SQL().ExecContext(ctx, db.Rebind(`DELETE FROM catalog_items WHERE id = ?`), movie.ID); err != nil {
			t.Fatalf("delete movie: %v", err)
		}
		if _, err := repos.ConversionJobs.GetByID(ctx, orphanJob.ID); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("expected cascade delete of conversion_jobs, got err=%v", err)
		}
	})

	t.Run("WatchProgressAndContinueWatching", func(t *testing.T) {
		_, repos := open(t)
		ctx := context.Background()

		uid := repository.NewID()
		user := &models.User{
			ID:       uid,
			UUID:     uid,
			Username: "watcher_" + uid[:8],
			Email:    "watcher_" + uid[:8] + "@example.com",
			Password: "pw",
		}
		viewer := &models.Viewer{Name: "Main", Color: "#1890ff", UserUUID: uid}
		if err := repos.Users.CreateWithDefaultViewer(ctx, user, viewer); err != nil {
			t.Fatalf("CreateWithDefaultViewer: %v", err)
		}
		t.Cleanup(func() { _ = repos.Users.Delete(context.Background(), uid) })

		readyMovie := &models.CatalogItem{Title: "Inception", Type: "movie", BGImage: "movies/inception/poster.jpg", Status: "Ready"}
		if err := repos.Catalog.Create(ctx, readyMovie); err != nil {
			t.Fatalf("Create readyMovie: %v", err)
		}
		inProgressMovie := &models.CatalogItem{Title: "Encoding Movie", Type: "movie", Status: "In-Progress"}
		if err := repos.Catalog.Create(ctx, inProgressMovie); err != nil {
			t.Fatalf("Create inProgressMovie: %v", err)
		}
		readyShow := &models.CatalogItem{Title: "Severance", Type: "tvshow", BGImage: "tvshows/severance/poster.jpg", Status: "Ready"}
		if err := repos.Catalog.Create(ctx, readyShow); err != nil {
			t.Fatalf("Create readyShow: %v", err)
		}

		t0 := time.Now().UTC().Truncate(time.Microsecond).Add(-4 * time.Hour)
		// Movie progress: upsert, update, complete (preserves first completed_at), then restart
		mp := &models.WatchProgress{
			ViewerID:        viewer.ID,
			CatalogItemID:   readyMovie.ID,
			SeasonNumber:    0,
			EpisodeNumber:   0,
			PositionSeconds: 600,
			DurationSeconds: 8880,
			Completed:       false,
			UpdatedAt:       t0,
		}
		if err := repos.WatchProgress.Upsert(ctx, mp); err != nil {
			t.Fatalf("Upsert movie #1: %v", err)
		}
		gotMP, err := repos.WatchProgress.Get(ctx, viewer.ID, readyMovie.ID, 0, 0)
		if err != nil || gotMP.PositionSeconds != 600 || gotMP.Completed || gotMP.CompletedAt != nil {
			t.Fatalf("Get movie #1 = (%+v, %v)", gotMP, err)
		}

		firstComplete := t0.Add(time.Hour)
		mp.PositionSeconds = 8500
		mp.Completed = true
		mp.CompletedAt = &firstComplete
		mp.UpdatedAt = firstComplete
		if err := repos.WatchProgress.Upsert(ctx, mp); err != nil {
			t.Fatalf("Upsert movie complete #1: %v", err)
		}
		secondComplete := t0.Add(2 * time.Hour)
		mp.PositionSeconds = 8800
		mp.Completed = true
		mp.CompletedAt = &secondComplete
		mp.UpdatedAt = secondComplete
		if err := repos.WatchProgress.Upsert(ctx, mp); err != nil {
			t.Fatalf("Upsert movie complete #2: %v", err)
		}
		gotMP, _ = repos.WatchProgress.Get(ctx, viewer.ID, readyMovie.ID, 0, 0)
		if gotMP.CompletedAt == nil || !gotMP.CompletedAt.Equal(firstComplete) {
			t.Fatalf("CompletedAt = %v, want preserved %v", gotMP.CompletedAt, firstComplete)
		}

		// Restart movie (completed -> false clears completed_at)
		mp.PositionSeconds = 120
		mp.Completed = false
		mp.UpdatedAt = t0.Add(3 * time.Hour)
		if err := repos.WatchProgress.Upsert(ctx, mp); err != nil {
			t.Fatalf("Upsert movie restart: %v", err)
		}
		gotMP, _ = repos.WatchProgress.Get(ctx, viewer.ID, readyMovie.ID, 0, 0)
		if gotMP.Completed || gotMP.CompletedAt != nil || gotMP.PositionSeconds != 120 {
			t.Fatalf("unexpected movie after restart: %+v", gotMP)
		}

		// In-progress catalog movie should NOT appear in Continue Watching
		if err := repos.WatchProgress.Upsert(ctx, &models.WatchProgress{
			ViewerID:        viewer.ID,
			CatalogItemID:   inProgressMovie.ID,
			PositionSeconds: 50,
			DurationSeconds: 1000,
			UpdatedAt:       t0.Add(3*time.Hour + 30*time.Minute),
		}); err != nil {
			t.Fatalf("Upsert inProgressMovie: %v", err)
		}

		// Show episodes: S1E1 completed, S1E2 older incomplete, S1E3 newer incomplete
		for _, ep := range []*models.WatchProgress{
			{ViewerID: viewer.ID, CatalogItemID: readyShow.ID, SeasonNumber: 1, EpisodeNumber: 1, PositionSeconds: 3000, DurationSeconds: 3000, Completed: true, UpdatedAt: t0},
			{ViewerID: viewer.ID, CatalogItemID: readyShow.ID, SeasonNumber: 1, EpisodeNumber: 2, PositionSeconds: 900, DurationSeconds: 3000, Completed: false, UpdatedAt: t0.Add(time.Hour)},
			{ViewerID: viewer.ID, CatalogItemID: readyShow.ID, SeasonNumber: 1, EpisodeNumber: 3, PositionSeconds: 450, DurationSeconds: 3000, Completed: false, UpdatedAt: t0.Add(3*time.Hour + 45*time.Minute)},
		} {
			if err := repos.WatchProgress.Upsert(ctx, ep); err != nil {
				t.Fatalf("Upsert show S%dE%d: %v", ep.SeasonNumber, ep.EpisodeNumber, err)
			}
		}

		showProgress, err := repos.WatchProgress.ListByViewerAndCatalog(ctx, viewer.ID, readyShow.ID)
		if err != nil || len(showProgress) != 3 || showProgress[0].EpisodeNumber != 1 || showProgress[2].EpisodeNumber != 3 {
			t.Fatalf("ListByViewerAndCatalog = (%+v, %v)", showProgress, err)
		}

		// Continue Watching: 2 cards total (readyShow collapsed to S1E3 first, then readyMovie)
		cw, err := repos.WatchProgress.ListContinueWatching(ctx, viewer.ID, 10)
		if err != nil {
			t.Fatalf("ListContinueWatching: %v", err)
		}
		if len(cw) != 2 {
			t.Fatalf("ContinueWatching len = %d, want 2: %+v", len(cw), cw)
		}
		if cw[0].CatalogItemID != readyShow.ID || cw[0].SeasonNumber != 1 || cw[0].EpisodeNumber != 3 || cw[0].Title != "Severance" || cw[0].BGImage != "tvshows/severance/poster.jpg" {
			t.Fatalf("unexpected ContinueWatching[0]: %+v", cw[0])
		}
		if cw[1].CatalogItemID != readyMovie.ID || cw[1].SeasonNumber != 0 || cw[1].EpisodeNumber != 0 || cw[1].Title != "Inception" {
			t.Fatalf("unexpected ContinueWatching[1]: %+v", cw[1])
		}

		// Limit respected
		cwOne, err := repos.WatchProgress.ListContinueWatching(ctx, viewer.ID, 1)
		if err != nil || len(cwOne) != 1 || cwOne[0].CatalogItemID != readyShow.ID {
			t.Fatalf("ListContinueWatching(limit=1) = (%+v, %v)", cwOne, err)
		}

		// Delete single entry & PurgeOlderThan & DeleteByCatalogItem
		if err := repos.WatchProgress.Delete(ctx, viewer.ID, readyMovie.ID, 0, 0); err != nil {
			t.Fatalf("Delete movie progress: %v", err)
		}
		if err := repos.WatchProgress.Delete(ctx, viewer.ID, readyMovie.ID, 0, 0); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("Delete missing err = %v, want ErrNotFound", err)
		}

		purged, err := repos.WatchProgress.PurgeOlderThan(ctx, t0.Add(30*time.Minute))
		if err != nil || purged != 1 {
			t.Fatalf("PurgeOlderThan = (%d, %v), want (1, nil)", purged, err)
		}

		if err := repos.WatchProgress.DeleteByCatalogItem(ctx, viewer.ID, readyShow.ID); err != nil {
			t.Fatalf("DeleteByCatalogItem: %v", err)
		}
		afterShow, err := repos.WatchProgress.ListByViewerAndCatalog(ctx, viewer.ID, readyShow.ID)
		if err != nil || len(afterShow) != 0 {
			t.Fatalf("expected 0 rows after DeleteByCatalogItem, got %d (err=%v)", len(afterShow), err)
		}

		// Cascade delete when user/viewer is deleted
		if err := repos.Users.Delete(ctx, uid); err != nil {
			t.Fatalf("Delete user: %v", err)
		}
		if _, err := repos.WatchProgress.Get(ctx, viewer.ID, inProgressMovie.ID, 0, 0); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("expected cascade delete of watch_progress, got err=%v", err)
		}
	})

	t.Run("IngestedFilesDedupe", func(t *testing.T) {
		db, repos := open(t)
		ctx := context.Background()

		show := &models.CatalogItem{Title: "Ingest Show " + repository.NewID(), Type: "tvshow", Status: "In-Progress"}
		if err := repos.Catalog.Create(ctx, show); err != nil {
			t.Fatalf("Create show: %v", err)
		}

		s1, e1 := 1, 1
		uid1 := "tg_unique_" + repository.NewID()
		uid2 := "tg_unique_" + repository.NewID()

		f1 := &models.IngestedFile{
			FileUniqueID:  uid1,
			CatalogItemID: show.ID,
			SeasonNumber:  &s1,
			EpisodeNumber: &e1,
		}
		if err := repos.IngestedFiles.Record(ctx, f1); err != nil {
			t.Fatalf("Record f1: %v", err)
		}
		if err := repos.IngestedFiles.Record(ctx, &models.IngestedFile{
			FileUniqueID:  uid1,
			CatalogItemID: show.ID,
		}); !errors.Is(err, repository.ErrConflict) {
			t.Fatalf("duplicate Record err = %v, want ErrConflict", err)
		}

		exists, err := repos.IngestedFiles.Exists(ctx, uid1)
		if err != nil || !exists {
			t.Fatalf("Exists(uid1) = (%v, %v), want (true, nil)", exists, err)
		}
		missing, err := repos.IngestedFiles.Exists(ctx, "no-such-file")
		if err != nil || missing {
			t.Fatalf("Exists(missing) = (%v, %v), want (false, nil)", missing, err)
		}

		got, err := repos.IngestedFiles.GetByUniqueID(ctx, uid1)
		if err != nil || got.CatalogItemID != show.ID || got.SeasonNumber == nil || *got.SeasonNumber != 1 || got.EpisodeNumber == nil || *got.EpisodeNumber != 1 {
			t.Fatalf("GetByUniqueID = (%+v, %v)", got, err)
		}
		if _, err := repos.IngestedFiles.GetByUniqueID(ctx, "no-such-file"); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("GetByUniqueID(missing) err = %v, want ErrNotFound", err)
		}

		f2 := &models.IngestedFile{
			FileUniqueID:  uid2,
			CatalogItemID: show.ID,
			IngestedAt:    time.Now().UTC().Add(time.Minute),
		}
		if err := repos.IngestedFiles.Record(ctx, f2); err != nil {
			t.Fatalf("Record f2: %v", err)
		}

		listed, err := repos.IngestedFiles.ListByCatalogItem(ctx, show.ID)
		if err != nil || len(listed) != 2 || listed[0].FileUniqueID != uid2 || listed[1].FileUniqueID != uid1 {
			t.Fatalf("ListByCatalogItem = (%+v, %v)", listed, err)
		}

		if err := repos.IngestedFiles.Delete(ctx, uid1); err != nil {
			t.Fatalf("Delete uid1: %v", err)
		}
		if err := repos.IngestedFiles.Delete(ctx, uid1); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("Delete uid1 second time err = %v, want ErrNotFound", err)
		}

		// Cascade delete when catalog_items row is removed
		if _, err := db.SQL().ExecContext(ctx, db.Rebind(`DELETE FROM catalog_items WHERE id = ?`), show.ID); err != nil {
			t.Fatalf("delete show: %v", err)
		}
		existsAfter, err := repos.IngestedFiles.Exists(ctx, uid2)
		if err != nil || existsAfter {
			t.Fatalf("expected cascade delete of ingested_files, got exists=%v err=%v", existsAfter, err)
		}
	})

	t.Run("AppSettingsLifecycle", func(t *testing.T) {
		_, repos := open(t)
		ctx := context.Background()

		key := "test_setting_" + repository.NewID()
		if _, err := repos.Settings.Get(ctx, key); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("Get(missing) err = %v, want ErrNotFound", err)
		}

		uid := repository.NewID()
		admin := &models.User{
			ID:       uid,
			UUID:     uid,
			Username: "settings_admin_" + uid[:8],
			Email:    "settings_admin_" + uid[:8] + "@example.com",
			Password: "pw",
			Role:     "admin",
		}
		if err := repos.Users.CreateWithDefaultViewer(ctx, admin, nil); err != nil {
			t.Fatalf("Create admin: %v", err)
		}

		s := &models.AppSetting{
			Key:       key,
			Value:     []byte(`{"mode":"balanced","crf":21}`),
			UpdatedBy: uid,
		}
		if err := repos.Settings.Upsert(ctx, s); err != nil {
			t.Fatalf("Upsert #1: %v", err)
		}

		got, err := repos.Settings.Get(ctx, key)
		if err != nil {
			t.Fatalf("Get #1: %v", err)
		}
		if got.Key != key || got.UpdatedBy != uid || len(got.Value) == 0 {
			t.Fatalf("unexpected setting #1: %+v", got)
		}

		// Update existing key
		s.Value = []byte(`{"mode":"permissive","crf":24}`)
		s.UpdatedAt = time.Now().UTC().Add(time.Minute)
		if err := repos.Settings.Upsert(ctx, s); err != nil {
			t.Fatalf("Upsert #2: %v", err)
		}
		got2, err := repos.Settings.Get(ctx, key)
		if err != nil || string(got2.Value) == string([]byte(`{"mode":"balanced","crf":21}`)) {
			t.Fatalf("Get #2 = (%+v, %v)", got2, err)
		}

		// Deleting user sets updated_by = NULL (ON DELETE SET NULL) without deleting setting
		if err := repos.Users.Delete(ctx, uid); err != nil {
			t.Fatalf("Delete user: %v", err)
		}
		gotAfterUserDel, err := repos.Settings.Get(ctx, key)
		if err != nil || gotAfterUserDel.UpdatedBy != "" {
			t.Fatalf("setting after user delete = (%+v, %v), want UpdatedBy empty", gotAfterUserDel, err)
		}

		if err := repos.Settings.Delete(ctx, key); err != nil {
			t.Fatalf("Delete setting: %v", err)
		}
		if err := repos.Settings.Delete(ctx, key); !errors.Is(err, repository.ErrNotFound) {
			t.Fatalf("Delete setting twice err = %v, want ErrNotFound", err)
		}
	})
}
