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
}
