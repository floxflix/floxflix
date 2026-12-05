package models

import "time"

const (
	ConversionJobStatusPending    = "pending"
	ConversionJobStatusProcessing = "processing"
	ConversionJobStatusCompleted  = "completed"
	ConversionJobStatusFailed     = "failed"
	ConversionJobStatusCancelled  = "cancelled"
)

type ConversionJob struct {
	ID              string     `json:"id"`
	UUID            string     `json:"uuid"`
	CatalogItemID   string     `json:"catalog_item_id"`
	SeasonNumber    *int       `json:"season_number,omitempty"`
	EpisodeNumber   *int       `json:"episode_number,omitempty"`
	ContentType     string     `json:"content_type"` // "movie" or "tvshow"
	InputPath       string     `json:"input_path"`
	OutputDir       string     `json:"output_dir"`
	OutputName      string     `json:"output_name"`
	ThumbnailPath   string     `json:"thumbnail_path,omitempty"`
	DurationSeconds float64    `json:"duration_seconds,omitempty"`
	Status          string     `json:"status"`
	ProgressPercent float64    `json:"progress_percent"`
	Attempts        int        `json:"attempts"`
	MaxAttempts     int        `json:"max_attempts"`
	LastError       string     `json:"last_error,omitempty"`
	Source          string     `json:"source"`
	WorkerID        string     `json:"worker_id,omitempty"`
	ClaimedAt       *time.Time `json:"claimed_at,omitempty"`
	QueuedAt        time.Time  `json:"queued_at"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
}
