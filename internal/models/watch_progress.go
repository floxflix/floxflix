package models

import "time"

type WatchProgress struct {
	ViewerID        string     `json:"viewer_id"`
	CatalogItemID   string     `json:"catalog_item_id"`
	SeasonNumber    int        `json:"season_number"`
	EpisodeNumber   int        `json:"episode_number"`
	PositionSeconds float64    `json:"position_seconds"`
	DurationSeconds float64    `json:"duration_seconds"`
	Completed       bool       `json:"completed"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// ContinueWatchingItem represents one collapsed card in a viewer's Continue Watching row.
type ContinueWatchingItem struct {
	CatalogItemID   string    `json:"catalog_item_id"`
	SeasonNumber    int       `json:"season_number"`
	EpisodeNumber   int       `json:"episode_number"`
	PositionSeconds float64   `json:"position_seconds"`
	DurationSeconds float64   `json:"duration_seconds"`
	UpdatedAt       time.Time `json:"updated_at"`
	Title           string    `json:"title"`
	Type            string    `json:"type"`
	BGImage         string    `json:"bg_image,omitempty"`
}
