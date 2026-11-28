package models

import "time"

type Address struct {
	Street  string `json:"street,omitempty"`
	City    string `json:"city,omitempty"`
	Country string `json:"country,omitempty"`
}

type Profile struct {
	FirstName   string  `json:"first_name,omitempty"`
	LastName    string  `json:"last_name,omitempty"`
	DateOfBirth string  `json:"date_of_birth,omitempty"`
	Address     Address `json:"address,omitempty"`
}

type User struct {
	ID           string     `json:"id"`
	UUID         string     `json:"uuid"`
	Username     string     `json:"username"`
	Password     string     `json:"password,omitempty"`
	Email        string     `json:"email"`
	Avatar       string     `json:"avatar,omitempty"`
	Role         string     `json:"role,omitempty"`
	Privileges   []string   `json:"privileges"`
	Profile      *Profile   `json:"profile,omitempty"`
	TokenVersion int        `json:"-"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
}

type UserResponse struct {
	ID         string     `json:"id"`
	UUID       string     `json:"uuid"`
	Username   string     `json:"username"`
	Email      string     `json:"email"`
	Avatar     string     `json:"avatar,omitempty"`
	Role       string     `json:"role,omitempty"`
	Privileges []string   `json:"privileges"`
	Profile    *Profile   `json:"profile,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}

func (u *User) ToResponse() UserResponse {
	return UserResponse{
		ID:         u.ID,
		UUID:       u.UUID,
		Username:   u.Username,
		Email:      u.Email,
		Avatar:     u.Avatar,
		Role:       u.Role,
		Privileges: u.Privileges,
		Profile:    u.Profile,
		CreatedAt:  u.CreatedAt,
		UpdatedAt:  u.UpdatedAt,
	}
}
