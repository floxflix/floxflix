package repository

import (
	"context"
	"time"

	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
)

// Repositories groups every domain repository backed by a shared *database.DB.
type Repositories struct {
	Users          UserRepository
	Viewers        ViewerRepository
	Tokens         TokenRepository
	Genres         GenreRepository
	Cast           CastRepository
	Catalog        CatalogRepository
	ConversionJobs ConversionJobRepository
	WatchProgress  WatchProgressRepository
	IngestedFiles  IngestedFileRepository
	Settings       SettingsRepository
}

// New constructs all domain repositories using db.
func New(db *database.DB) *Repositories {
	return &Repositories{
		Users:          NewUserRepository(db),
		Viewers:        NewViewerRepository(db),
		Tokens:         NewTokenRepository(db),
		Genres:         NewGenreRepository(db),
		Cast:           NewCastRepository(db),
		Catalog:        NewCatalogRepository(db),
		ConversionJobs: NewConversionJobRepository(db),
		WatchProgress:  NewWatchProgressRepository(db),
		IngestedFiles:  NewIngestedFileRepository(db),
		Settings:       NewSettingsRepository(db),
	}
}

type UserPatch struct {
	Username   *string
	Email      *string
	Password   *string
	Avatar     *string
	Role       *string
	Privileges []string
	HasPrivs   bool
	Profile    *models.Profile
	HasProfile bool
}

type UserRepository interface {
	List(ctx context.Context) ([]models.User, error)
	GetByID(ctx context.Context, id string) (*models.User, error)
	GetByUsername(ctx context.Context, username string) (*models.User, error)
	ExistsByUsernameOrEmail(ctx context.Context, username, email string) (bool, error)
	CreateWithDefaultViewer(ctx context.Context, user *models.User, viewer *models.Viewer) error
	Update(ctx context.Context, id string, patch UserPatch) error
	Delete(ctx context.Context, id string) error
}

type ViewerPatch struct {
	Name                  *string
	Color                 *string
	PinHash               *string
	UsePin                *bool
	Status                *string
	MaxMaturityRating     *string
	PreferredAudioLang    *string
	PreferredSubtitleLang *string
}

type ViewerRepository interface {
	ListByUser(ctx context.Context, userID string) ([]models.Viewer, error)
	GetByIDAndUser(ctx context.Context, id, userID string) (*models.Viewer, error)
	Create(ctx context.Context, viewer *models.Viewer) error
	Update(ctx context.Context, id, userID string, patch ViewerPatch) error
	Delete(ctx context.Context, id, userID string) error
}

type TokenRepository interface {
	Blacklist(ctx context.Context, tok models.BlacklistedToken) error
	IsBlacklisted(ctx context.Context, jti string) (bool, error)
	PurgeExpired(ctx context.Context, before time.Time) (int64, error)
}

type GenreRepository interface {
	List(ctx context.Context) ([]models.Genre, error)
	GetByID(ctx context.Context, id string) (*models.Genre, error)
	Create(ctx context.Context, genre *models.Genre) error
	Update(ctx context.Context, id, name string) error
	Delete(ctx context.Context, id string) error
}

type CastPatch struct {
	Name        *string
	BirthDate   *string
	Nationality *string
	Gender      *string
}

type CastRepository interface {
	List(ctx context.Context) ([]models.Cast, error)
	GetByID(ctx context.Context, id string) (*models.Cast, error)
	Create(ctx context.Context, member *models.Cast) error
	Update(ctx context.Context, id string, patch CastPatch) error
	Delete(ctx context.Context, id string) error
}

type EpisodePatch struct {
	Title                   *string
	SkipIntroDisplayMessage *string
	IntroStartTime          *string
	IntroEndTime            *string
	NextEpisodeTime         *string
}

type CatalogRepository interface {
	List(ctx context.Context) ([]models.CatalogItem, error)
	ListByType(ctx context.Context, contentType string, limit, offset int) ([]models.CatalogItem, int64, error)
	SearchByTitle(ctx context.Context, query string) ([]models.CatalogItem, error)
	GetByID(ctx context.Context, id string) (*models.CatalogItem, error)
	GetSeasonEpisodes(ctx context.Context, catalogID string, seasonNumber int) ([]models.Episode, error)
	Create(ctx context.Context, item *models.CatalogItem) error
	AddEpisode(ctx context.Context, catalogID string, seasonNumber int, ep models.Episode) error
	UpdateEpisodeMetadata(ctx context.Context, catalogID string, seasonNumber, episodeNumber int, patch EpisodePatch) error
	MarkMovieReady(ctx context.Context, catalogID, filePath, thumbnailPath string, durationSeconds float64) error
	MarkEpisodeReady(ctx context.Context, catalogID string, seasonNumber, episodeNumber int, filePath, thumbnailPath string, durationSeconds float64) error
}

type ConversionJobRepository interface {
	Enqueue(ctx context.Context, job *models.ConversionJob) error
	GetByID(ctx context.Context, id string) (*models.ConversionJob, error)
	List(ctx context.Context, status string) ([]models.ConversionJob, error)
	ListByCatalogItem(ctx context.Context, catalogID string) ([]models.ConversionJob, error)
	ClaimNext(ctx context.Context, workerID string) (*models.ConversionJob, error)
	UpdateProgress(ctx context.Context, id string, progressPercent float64) error
	MarkCompleted(ctx context.Context, id string, durationSeconds float64, thumbnailPath string) error
	MarkFailed(ctx context.Context, id string, lastErr string) error
	Retry(ctx context.Context, id string, lastErr string) (bool, error)
	Cancel(ctx context.Context, id string) error
	ResetOrphaned(ctx context.Context, claimedBefore time.Time) (int64, error)
	DeleteFinished(ctx context.Context, olderThan time.Time) (int64, error)
}

type WatchProgressRepository interface {
	Upsert(ctx context.Context, progress *models.WatchProgress) error
	Get(ctx context.Context, viewerID, catalogID string, seasonNumber, episodeNumber int) (*models.WatchProgress, error)
	ListByViewerAndCatalog(ctx context.Context, viewerID, catalogID string) ([]models.WatchProgress, error)
	ListContinueWatching(ctx context.Context, viewerID string, limit int) ([]models.ContinueWatchingItem, error)
	Delete(ctx context.Context, viewerID, catalogID string, seasonNumber, episodeNumber int) error
	DeleteByCatalogItem(ctx context.Context, viewerID, catalogID string) error
	PurgeOlderThan(ctx context.Context, before time.Time) (int64, error)
}

type IngestedFileRepository interface {
	Record(ctx context.Context, file *models.IngestedFile) error
	GetByUniqueID(ctx context.Context, fileUniqueID string) (*models.IngestedFile, error)
	Exists(ctx context.Context, fileUniqueID string) (bool, error)
	ListByCatalogItem(ctx context.Context, catalogID string) ([]models.IngestedFile, error)
	Delete(ctx context.Context, fileUniqueID string) error
}

type SettingsRepository interface {
	Get(ctx context.Context, key string) (*models.AppSetting, error)
	Upsert(ctx context.Context, setting *models.AppSetting) error
	Delete(ctx context.Context, key string) error
}
