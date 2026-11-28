package models

import "time"

type Episode struct {
	ID                      string    `json:"id,omitempty"`
	EpisodeNumber           int       `json:"episode_number"`
	Title                   string    `json:"title,omitempty"`
	DurationSeconds         float64   `json:"duration_seconds,omitempty"`
	FilePath                string    `json:"file_path,omitempty"`
	ThumbailPath            string    `json:"thumbail_path,omitempty"`
	Status                  string    `json:"status,omitempty"`
	SkipIntroDisplayMessage string    `json:"skip_intro_display_message,omitempty"`
	IntroStartTime          string    `json:"intro_start_time,omitempty"`
	IntroEndTime            string    `json:"intro_end_time,omitempty"`
	NextEpisodeTime         string    `json:"next_episode_time,omitempty"`
	CreatedAt               time.Time `json:"created_at,omitempty"`
	UpdatedAt               time.Time `json:"updated_at,omitempty"`
}

type Season struct {
	SeasonNumber int       `json:"season_number"`
	Episodes     []Episode `json:"episodes"`
}

type CatalogItem struct {
	ID                      string    `json:"id"`
	UUID                    string    `json:"uuid"`
	Title                   string    `json:"title"`
	Type                    string    `json:"type"` // "movie" or "tvshow"
	ReleaseYear             int       `json:"release_year"`
	Genre                   []string  `json:"genre"`
	Rating                  float64   `json:"rating"`
	MaturityRating          string    `json:"maturity_rating,omitempty"`
	Description             string    `json:"description,omitempty"`
	Cast                    []string  `json:"cast,omitempty"`
	DurationSeconds         float64   `json:"duration_seconds,omitempty"`
	FilePath                string    `json:"file_path,omitempty"`
	BGImage                 string    `json:"bg_image,omitempty"`
	SkipIntroDisplayMessage string    `json:"skip_intro_display_message,omitempty"`
	IntroStartTime                  string    `json:"intro_start_time,omitempty"`
	IntroEndTime                    string    `json:"intro_end_time,omitempty"`
	DefaultNextEpisodeOffsetSeconds *int      `json:"default_next_episode_offset_seconds,omitempty"`
	Status                          string    `json:"status"`
	Source                  string    `json:"source,omitempty"`
	SourceRef               string    `json:"source_ref,omitempty"`
	Seasons                 []Season  `json:"seasons,omitempty"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

type Pagination struct {
	Page       int   `json:"page"`
	PerPage    int   `json:"per_page"`
	Total      int64 `json:"total"`
	TotalPages int64 `json:"total_pages"`
}
