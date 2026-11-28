package models

import "time"

type Viewer struct {
	ID                    string     `json:"id"`
	UUID                  string     `json:"uuid"`
	Name                  string     `json:"name"`
	Color                 string     `json:"color"`
	Pin                   string     `json:"pin,omitempty"`
	UsePin                bool       `json:"use_pin"`
	Status                string     `json:"status,omitempty"`
	UserUUID              string     `json:"user_uuid"`
	MaxMaturityRating     string     `json:"max_maturity_rating,omitempty"`
	PreferredAudioLang    string     `json:"preferred_audio_lang,omitempty"`
	PreferredSubtitleLang string     `json:"preferred_subtitle_lang,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             *time.Time `json:"updated_at,omitempty"`
}

type ViewerResponse struct {
	ID                    string     `json:"id"`
	UUID                  string     `json:"uuid"`
	Name                  string     `json:"name"`
	Color                 string     `json:"color"`
	UsePin                bool       `json:"use_pin"`
	Status                string     `json:"status,omitempty"`
	UserUUID              string     `json:"user_uuid"`
	MaxMaturityRating     string     `json:"max_maturity_rating,omitempty"`
	PreferredAudioLang    string     `json:"preferred_audio_lang,omitempty"`
	PreferredSubtitleLang string     `json:"preferred_subtitle_lang,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             *time.Time `json:"updated_at,omitempty"`
}

func (v *Viewer) ToResponse() ViewerResponse {
	return ViewerResponse{
		ID:                    v.ID,
		UUID:                  v.UUID,
		Name:                  v.Name,
		Color:                 v.Color,
		UsePin:                v.UsePin,
		Status:                v.Status,
		UserUUID:              v.UserUUID,
		MaxMaturityRating:     v.MaxMaturityRating,
		PreferredAudioLang:    v.PreferredAudioLang,
		PreferredSubtitleLang: v.PreferredSubtitleLang,
		CreatedAt:             v.CreatedAt,
		UpdatedAt:             v.UpdatedAt,
	}
}
