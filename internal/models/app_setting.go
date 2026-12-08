package models

import (
	"encoding/json"
	"time"
)

const (
	SettingKeyFFmpegConfig = "ffmpeg_config"
)

type AppSetting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy string          `json:"updated_by,omitempty"`
	UpdatedAt time.Time       `json:"updated_at"`
}
