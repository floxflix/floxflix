package models

import "time"

type IngestedFile struct {
	FileUniqueID  string    `json:"file_unique_id"`
	CatalogItemID string    `json:"catalog_item_id"`
	SeasonNumber  *int      `json:"season_number,omitempty"`
	EpisodeNumber *int      `json:"episode_number,omitempty"`
	IngestedAt    time.Time `json:"ingested_at"`
}
