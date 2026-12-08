package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/floxflix/floxflix/internal/storage"
)

// ResolveFFmpegConfig loads ffmpeg_config from app_settings when present,
// falling back to server environment defaults.
func ResolveFFmpegConfig(ctx context.Context, settings repository.SettingsRepository, serverCfg *config.Config) (models.FFmpegConfig, string, *models.AppSetting) {
	segTime, segType, listSize := 10, "fmp4", 0
	if serverCfg != nil {
		segTime = serverCfg.HLSSegmentTime
		segType = serverCfg.HLSSegmentType
		listSize = serverCfg.HLSListSize
	}
	base := models.DefaultFFmpegConfig(segTime, segType, listSize)

	if settings == nil {
		return base, "default", nil
	}

	row, err := settings.Get(ctx, models.SettingKeyFFmpegConfig)
	if err != nil {
		if !errors.Is(err, repository.ErrNotFound) {
			log.Printf("ffmpeg_config load error (falling back to defaults): %v", err)
		}
		return base, "default", nil
	}

	resolved := base
	if err := json.Unmarshal(row.Value, &resolved); err != nil {
		log.Printf("ffmpeg_config decode error (falling back to defaults): %v", err)
		return base, "default", nil
	}
	resolved.Normalize()
	if err := resolved.Validate(); err != nil {
		log.Printf("ffmpeg_config validation error (falling back to defaults): %v", err)
		return base, "default", nil
	}
	return resolved, "database", row
}

// isSafeToCopyVideo evaluates whether the probed video stream can be
// stream-copied (-c:v copy) under the active FFmpegConfig policy.
func isSafeToCopyVideo(inputPath string, info mediaInfo, cfg models.FFmpegConfig) bool {
	vc := cfg.VideoCopy

	if vc.Mode == models.VideoCopyModeNever {
		return false
	}

	// Multi-rendition ABR requires aligned keyframes across rungs. Unless
	// allow_source_rung_copy is explicitly enabled, re-encode every rung.
	if cfg.AdaptiveStreaming.Enabled && !cfg.AdaptiveStreaming.AllowSourceRungCopy {
		return false
	}

	codec := strings.ToLower(info.VideoCodec)
	if codec == "" || !slices.Contains(vc.AllowedCodecs, codec) {
		return false
	}

	// Never copy HEVC into MPEG-TS.
	if codec == "hevc" && cfg.HLS.SegmentType == "mpegts" {
		return false
	}

	// In "always" mode, codec match is sufficient (unless ABR strict source-rung
	// copy requires GOP verification below).
	abrStrict := cfg.AdaptiveStreaming.Enabled && cfg.AdaptiveStreaming.AllowSourceRungCopy
	if vc.Mode == models.VideoCopyModeAlways && !abrStrict {
		return true
	}

	if len(vc.AllowedPixFmts) > 0 && !slices.Contains(vc.AllowedPixFmts, strings.ToLower(info.PixFmt)) {
		return false
	}

	if vc.RequireProgressive && info.FieldOrder != "" && info.FieldOrder != "progressive" {
		return false
	}

	if len(vc.AllowedProfiles) > 0 && !slices.Contains(vc.AllowedProfiles, info.VideoProfile) {
		return false
	}

	if vc.MaxLevel > 0 && info.Level > vc.MaxLevel {
		return false
	}

	requireX264 := vc.RequireX264Header || abrStrict
	requireVBV := vc.RequireVBV
	rejectOpenGOP := vc.RejectOpenGOP || abrStrict
	enforceKeyint := vc.EnforceKeyint || abrStrict
	keyintMult := vc.MaxKeyintMultiplier
	if keyintMult <= 0 {
		keyintMult = 1.0
	}
	if abrStrict && keyintMult > 1.0 {
		keyintMult = 1.0
	}

	if requireX264 || requireVBV || rejectOpenGOP || enforceKeyint {
		x264Header := extractX264Header(inputPath)
		if x264Header == "" {
			if requireX264 || requireVBV {
				return false
			}
			// Balanced/custom mode without mandatory x264 SEI header allows
			// hardware-encoded streams (NVENC/VideoToolbox/QSV) to remux.
			return true
		}

		if requireVBV && (!strings.Contains(x264Header, "vbv_maxrate=") || !strings.Contains(x264Header, "vbv_bufsize=")) {
			return false
		}

		if rejectOpenGOP && (strings.Contains(x264Header, "open_gop=1") || strings.Contains(x264Header, "interlaced=1")) {
			return false
		}

		if enforceKeyint {
			keyint := parseIntOption(x264Header, `keyint=(\d+)`)
			if keyint <= 0 || info.FrameRate <= 0 {
				return false
			}
			maxAllowedKeyint := int(math.Ceil(info.FrameRate * float64(cfg.HLS.SegmentTime) * keyintMult))
			if keyint > maxAllowedKeyint {
				return false
			}
		}
	}

	return true
}

// isSafeToCopyAudio evaluates whether the probed audio stream can be
// stream-copied (-c:a copy) under the active FFmpegConfig policy.
func isSafeToCopyAudio(info mediaInfo, cfg models.FFmpegConfig) bool {
	ac := cfg.AudioCopy
	if ac.Mode == models.AudioCopyModeNever {
		return false
	}

	codec := strings.ToLower(info.AudioCodec)
	if codec == "" || !slices.Contains(ac.AllowedCodecs, codec) {
		return false
	}

	if codec == "mp3" && cfg.HLS.SegmentType == "fmp4" {
		return false
	}

	if ac.MaxChannels > 0 && info.AudioChannels > ac.MaxChannels {
		return false
	}

	return true
}

func segmentExtForType(segmentType string) string {
	if segmentType == "fmp4" {
		return "m4s"
	}
	return "ts"
}

// BuildFFmpegArgs constructs the full ffmpeg CLI argument vector for a
// single-rendition HLS conversion using validated FFmpegConfig settings.
func BuildFFmpegArgs(cfg models.FFmpegConfig, inputPath, fullOutputDir, outputName string, info mediaInfo, canCopyVideo, canCopyAudio bool) []string {
	var videoArgs []string
	if canCopyVideo {
		videoArgs = []string{"-c:v", "copy"}
		if cfg.HLS.SegmentType == "mpegts" {
			videoArgs = append(videoArgs, "-bsf:v", "h264_mp4toannexb")
		}
	} else {
		videoArgs = []string{
			"-c:v", cfg.VideoEncode.Codec,
			"-preset", cfg.VideoEncode.Preset,
			"-crf", strconv.Itoa(cfg.VideoEncode.CRF),
			"-pix_fmt", cfg.VideoEncode.PixFmt,
		}
		if cfg.VideoEncode.Profile != "" {
			videoArgs = append(videoArgs, "-profile:v", cfg.VideoEncode.Profile)
		}
		if cfg.VideoEncode.Level != "" {
			videoArgs = append(videoArgs, "-level:v", cfg.VideoEncode.Level)
		}
		if cfg.VideoEncode.Maxrate != "" && cfg.VideoEncode.Bufsize != "" {
			videoArgs = append(videoArgs, "-maxrate", cfg.VideoEncode.Maxrate, "-bufsize", cfg.VideoEncode.Bufsize)
		}
		if cfg.VideoEncode.Threads > 0 {
			videoArgs = append(videoArgs, "-threads", strconv.Itoa(cfg.VideoEncode.Threads))
		}
		if cfg.VideoEncode.ForceKeyframes {
			videoArgs = append(videoArgs,
				"-sc_threshold", "0",
				"-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d)", cfg.HLS.SegmentTime),
			)
		}
	}

	var audioArgs []string
	if canCopyAudio {
		audioArgs = []string{"-c:a", "copy"}
		if cfg.HLS.SegmentType == "fmp4" && strings.ToLower(info.AudioCodec) == "aac" {
			audioArgs = append(audioArgs, "-bsf:a", "aac_adtstoasc")
		}
	} else {
		audioArgs = []string{
			"-c:a", cfg.AudioEncode.Codec,
			"-b:a", cfg.AudioEncode.Bitrate,
		}
		if cfg.AudioEncode.Channels > 0 {
			audioArgs = append(audioArgs, "-ac", strconv.Itoa(cfg.AudioEncode.Channels))
		}
	}

	outputPath := filepath.Join(fullOutputDir, storage.PlaylistFile(outputName))
	segmentFilename := filepath.Join(fullOutputDir, storage.SegmentPattern(outputName, segmentExtForType(cfg.HLS.SegmentType)))

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", inputPath,
		"-map", "0:v:0",
		"-map", "0:a:0?", // '?' avoids error when source has no audio stream
	}
	args = append(args, videoArgs...)
	args = append(args, audioArgs...)

	args = append(args,
		"-f", "hls",
		"-hls_time", strconv.Itoa(cfg.HLS.SegmentTime),
		"-hls_list_size", strconv.Itoa(cfg.HLS.ListSize),
		"-hls_segment_type", cfg.HLS.SegmentType,
	)
	if cfg.HLS.PlaylistType != "" {
		args = append(args, "-hls_playlist_type", cfg.HLS.PlaylistType)
	}
	if cfg.HLS.IndependentSegments {
		args = append(args, "-hls_flags", "independent_segments")
	}
	args = append(args,
		"-hls_segment_filename", segmentFilename,
		outputPath,
	)

	return args
}

// FFmpegPreview is returned by POST /v1/api/settings/ffmpeg/preview so admins
// can inspect the exact commands FFmpeg will run before saving.
type FFmpegPreview struct {
	CopyCommand              string   `json:"copy_command"`
	TranscodeCommand         string   `json:"transcode_command"`
	AdaptiveStreamingEnabled bool     `json:"adaptive_streaming_enabled"`
	AdaptiveLadderSummary    []string `json:"adaptive_ladder_summary,omitempty"`
	Notes                    []string `json:"notes,omitempty"`
}

// PreviewFFmpegCommands renders representative copy & transcode FFmpeg command
// templates for a validated FFmpegConfig.
func PreviewFFmpegCommands(cfg models.FFmpegConfig) FFmpegPreview {
	sampleInfo := mediaInfo{VideoCodec: "h264", AudioCodec: "aac", PixFmt: "yuv420p"}

	copyArgs := BuildFFmpegArgs(cfg, "<input>", "<output_dir>", "index", sampleInfo, true, cfg.AudioCopy.Mode != models.AudioCopyModeNever)
	transcodeArgs := BuildFFmpegArgs(cfg, "<input>", "<output_dir>", "index", sampleInfo, false, false)

	preview := FFmpegPreview{
		CopyCommand:              "ffmpeg " + strings.Join(copyArgs, " "),
		TranscodeCommand:         "ffmpeg " + strings.Join(transcodeArgs, " "),
		AdaptiveStreamingEnabled: cfg.AdaptiveStreaming.Enabled,
	}

	if cfg.VideoCopy.Mode == models.VideoCopyModeNever {
		preview.CopyCommand = ""
		preview.Notes = append(preview.Notes, "video_copy.mode=never: video is always re-encoded.")
	}
	if cfg.AdaptiveStreaming.Enabled {
		for _, rung := range cfg.AdaptiveStreaming.Rungs {
			preview.AdaptiveLadderSummary = append(preview.AdaptiveLadderSummary,
				fmt.Sprintf("%s (%dp): video=%s, audio=%s", rung.Name, rung.Height, rung.VideoBitrate, rung.AudioBitrate),
			)
		}
		if !cfg.AdaptiveStreaming.AllowSourceRungCopy {
			preview.Notes = append(preview.Notes, "Adaptive Streaming enabled: all rungs re-encode for aligned keyframes.")
		} else {
			preview.Notes = append(preview.Notes, "Adaptive Streaming enabled with allow_source_rung_copy: top rung may stream-copy only when strict GOP alignment checks pass.")
		}
	}
	if cfg.Pipeline.KeepSource {
		preview.Notes = append(preview.Notes, "keep_source=true: original uploaded files will be retained after conversion.")
	}

	return preview
}
