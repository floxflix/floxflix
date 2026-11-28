package models

import "time"

type Genre struct {
	ID        string    `json:"id"`
	UUID      string    `json:"uuid"`
	Genre     string    `json:"genre"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type GenreResponse struct {
	ID        string    `json:"id"`
	UUID      string    `json:"uuid"`
	Genre     string    `json:"genre"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (g *Genre) ToResponse() GenreResponse {
	return GenreResponse{
		ID:        g.ID,
		UUID:      g.UUID,
		Genre:     g.Genre,
		CreatedAt: g.CreatedAt,
		UpdatedAt: g.UpdatedAt,
	}
}
