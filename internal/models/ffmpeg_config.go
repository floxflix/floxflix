package models

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	VideoCopyModeStrict     = "strict"
	VideoCopyModeBalanced   = "balanced"
	VideoCopyModePermissive = "permissive"
	VideoCopyModeAlways     = "always"
	VideoCopyModeNever      = "never"
	VideoCopyModeCustom     = "custom"

	AudioCopyModeCompatible = "copy_compatible"
	AudioCopyModeNever      = "never"

	HWAccelNone         = "none"
	HWAccelVAAPI        = "vaapi"
	HWAccelNVENC        = "nvenc"
	HWAccelQSV          = "qsv"
	HWAccelVideoToolbox = "videotoolbox"

	ImageSubtitlePolicySkipWarn = "skip_warn"
	ImageSubtitlePolicyIgnore   = "ignore"
)

type VideoCopyConfig struct {
	Mode                string   `json:"mode"`
	AllowedCodecs       []string `json:"allowed_codecs"`
	AllowedPixFmts      []string `json:"allowed_pix_fmts"`
	RequireProgressive  bool     `json:"require_progressive"`
	AllowedProfiles     []string `json:"allowed_profiles"`
	MaxLevel            int      `json:"max_level"`
	RequireX264Header   bool     `json:"require_x264_header"`
	RequireVBV          bool     `json:"require_vbv"`
	RejectOpenGOP       bool     `json:"reject_open_gop"`
	EnforceKeyint       bool     `json:"enforce_keyint"`
	MaxKeyintMultiplier float64  `json:"max_keyint_multiplier"`
}

type AudioCopyConfig struct {
	Mode          string   `json:"mode"`
	AllowedCodecs []string `json:"allowed_codecs"`
	MaxChannels   int      `json:"max_channels"`
}

type VideoEncodeConfig struct {
	Codec          string `json:"codec"`
	HWAccel        string `json:"hwaccel"`
	Preset         string `json:"preset"`
	CRF            int    `json:"crf"`
	PixFmt         string `json:"pix_fmt"`
	Profile        string `json:"profile"`
	Level          string `json:"level"`
	Maxrate        string `json:"maxrate"`
	Bufsize        string `json:"bufsize"`
	ForceKeyframes bool   `json:"force_keyframes"`
	TonemapHDR     bool   `json:"tonemap_hdr"`
	Threads        int    `json:"threads"`
}

type AudioEncodeConfig struct {
	Codec               string `json:"codec"`
	Bitrate             string `json:"bitrate"`
	Channels            int    `json:"channels"`
	MapAllTracks        bool   `json:"map_all_tracks"`
	SurroundPassthrough bool   `json:"surround_passthrough"`
}

type SubtitlesConfig struct {
	ExtractText         bool   `json:"extract_text"`
	PickupSidecar       bool   `json:"pickup_sidecar"`
	ImageSubtitlePolicy string `json:"image_subtitle_policy"`
}

type ABRRung struct {
	Name         string `json:"name"`
	Height       int    `json:"height"`
	VideoBitrate string `json:"video_bitrate"`
	AudioBitrate string `json:"audio_bitrate"`
}

type AdaptiveStreamingConfig struct {
	Enabled             bool      `json:"enabled"`
	NeverUpscale        bool      `json:"never_upscale"`
	AllowSourceRungCopy bool      `json:"allow_source_rung_copy"`
	Rungs               []ABRRung `json:"rungs"`
}

type HLSConfig struct {
	SegmentTime         int    `json:"segment_time"`
	SegmentType         string `json:"segment_type"`
	PlaylistType        string `json:"playlist_type"`
	ListSize            int    `json:"list_size"`
	IndependentSegments bool   `json:"independent_segments"`
}

type PipelineConfig struct {
	KeepSource bool `json:"keep_source"`
}

type FFmpegConfig struct {
	VideoCopy         VideoCopyConfig         `json:"video_copy"`
	AudioCopy         AudioCopyConfig         `json:"audio_copy"`
	VideoEncode       VideoEncodeConfig       `json:"video_encode"`
	AudioEncode       AudioEncodeConfig       `json:"audio_encode"`
	Subtitles         SubtitlesConfig         `json:"subtitles"`
	AdaptiveStreaming AdaptiveStreamingConfig `json:"adaptive_streaming"`
	HLS               HLSConfig               `json:"hls"`
	Pipeline          PipelineConfig          `json:"pipeline"`
}

type VideoCopyPresetInfo struct {
	Mode        string          `json:"mode"`
	Label       string          `json:"label"`
	Description string          `json:"description"`
	Config      VideoCopyConfig `json:"config"`
}

var (
	reRateCap     = regexp.MustCompile(`^[1-9][0-9]{0,4}[kKmM]$`)
	reRungBitrate = regexp.MustCompile(`^[1-9][0-9]{2,4}[kKmM]$`)

	allowedVideoCopyCodecs = map[string]bool{
		"h264": true,
		"hevc": true,
	}
	allowedPixFmts = map[string]bool{
		"yuv420p":     true,
		"yuv420p10le": true,
	}
	allowedH264Profiles = map[string]bool{
		"Baseline":             true,
		"Constrained Baseline": true,
		"Main":                 true,
		"High":                 true,
		"High 10":              true,
		"Main 10":              true,
	}
	allowedAudioCopyCodecs = map[string]bool{
		"aac":  true,
		"mp3":  true,
		"ac3":  true,
		"eac3": true,
	}
	allowedAudioChannels = map[int]bool{
		0: true,
		1: true,
		2: true,
		6: true,
		8: true,
	}
	allowedEncodeAudioChannels = map[int]bool{
		0: true,
		1: true,
		2: true,
		6: true,
	}
	hwaccelToCodec = map[string]string{
		HWAccelNone:         "libx264",
		HWAccelNVENC:        "h264_nvenc",
		HWAccelVAAPI:        "h264_vaapi",
		HWAccelQSV:          "h264_qsv",
		HWAccelVideoToolbox: "h264_videotoolbox",
	}
	allowedPresets = map[string]bool{
		"ultrafast": true,
		"superfast": true,
		"veryfast":  true,
		"faster":    true,
		"fast":      true,
		"medium":    true,
		"slow":      true,
		"slower":    true,
		"veryslow":  true,
	}
	allowedEncodeProfiles = map[string]bool{
		"":         true,
		"baseline": true,
		"main":     true,
		"high":     true,
	}
	allowedEncodeLevels = map[string]bool{
		"":    true,
		"3.1": true,
		"4.0": true,
		"4.1": true,
		"4.2": true,
		"5.0": true,
		"5.1": true,
	}
	allowedAudioBitrates = map[string]bool{
		"64k":  true,
		"96k":  true,
		"128k": true,
		"160k": true,
		"192k": true,
		"256k": true,
		"320k": true,
	}
	allowedRungHeights = map[int]bool{
		2160: true,
		1440: true,
		1080: true,
		720:  true,
		480:  true,
		360:  true,
	}
)

// DefaultFFmpegConfig returns the built-in FFmpeg configuration seeded from
// server HLS environment defaults. Defaults match FloxFlix's existing behavior
// 1-to-1 (strict Smart TV canCopy, single-rendition, libx264 veryfast CRF 23).
func DefaultFFmpegConfig(hlsSegmentTime int, hlsSegmentType string, hlsListSize int) FFmpegConfig {
	if hlsSegmentTime < 2 || hlsSegmentTime > 30 {
		hlsSegmentTime = 10
	}
	if hlsSegmentType != "fmp4" && hlsSegmentType != "mpegts" {
		hlsSegmentType = "fmp4"
	}
	if hlsListSize < 0 || hlsListSize > 1000 {
		hlsListSize = 0
	}

	vc, _ := VideoCopyPreset(VideoCopyModeStrict, hlsSegmentType)

	return FFmpegConfig{
		VideoCopy: vc,
		AudioCopy: AudioCopyConfig{
			Mode:          AudioCopyModeCompatible,
			AllowedCodecs: []string{"aac"},
			MaxChannels:   0,
		},
		VideoEncode: VideoEncodeConfig{
			Codec:          "libx264",
			HWAccel:        HWAccelNone,
			Preset:         "veryfast",
			CRF:            23,
			PixFmt:         "yuv420p",
			ForceKeyframes: true,
			TonemapHDR:     true,
			Threads:        0,
		},
		AudioEncode: AudioEncodeConfig{
			Codec:               "aac",
			Bitrate:             "128k",
			Channels:            2,
			MapAllTracks:        false,
			SurroundPassthrough: false,
		},
		Subtitles: SubtitlesConfig{
			ExtractText:         false,
			PickupSidecar:       false,
			ImageSubtitlePolicy: ImageSubtitlePolicySkipWarn,
		},
		AdaptiveStreaming: AdaptiveStreamingConfig{
			Enabled:             false,
			NeverUpscale:        true,
			AllowSourceRungCopy: false,
			Rungs: []ABRRung{
				{Name: "1080p", Height: 1080, VideoBitrate: "5000k", AudioBitrate: "128k"},
				{Name: "720p", Height: 720, VideoBitrate: "2800k", AudioBitrate: "128k"},
				{Name: "480p", Height: 480, VideoBitrate: "1400k", AudioBitrate: "96k"},
			},
		},
		HLS: HLSConfig{
			SegmentTime:         hlsSegmentTime,
			SegmentType:         hlsSegmentType,
			PlaylistType:        "vod",
			ListSize:            hlsListSize,
			IndependentSegments: true,
		},
		Pipeline: PipelineConfig{
			KeepSource: false,
		},
	}
}

// VideoCopyPreset returns the canonical VideoCopyConfig for a named preset.
func VideoCopyPreset(mode, segmentType string) (VideoCopyConfig, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case VideoCopyModeStrict:
		return VideoCopyConfig{
			Mode:                VideoCopyModeStrict,
			AllowedCodecs:       []string{"h264"},
			AllowedPixFmts:      []string{"yuv420p"},
			RequireProgressive:  true,
			AllowedProfiles:     []string{"Baseline", "Constrained Baseline", "Main", "High"},
			MaxLevel:            42,
			RequireX264Header:   true,
			RequireVBV:          true,
			RejectOpenGOP:       true,
			EnforceKeyint:       true,
			MaxKeyintMultiplier: 1.0,
		}, true
	case VideoCopyModeBalanced:
		return VideoCopyConfig{
			Mode:                VideoCopyModeBalanced,
			AllowedCodecs:       []string{"h264"},
			AllowedPixFmts:      []string{"yuv420p"},
			RequireProgressive:  true,
			AllowedProfiles:     []string{"Baseline", "Constrained Baseline", "Main", "High"},
			MaxLevel:            42,
			RequireX264Header:   false,
			RequireVBV:          false,
			RejectOpenGOP:       true,
			EnforceKeyint:       true,
			MaxKeyintMultiplier: 2.0,
		}, true
	case VideoCopyModePermissive:
		codecs := []string{"h264"}
		pixFmts := []string{"yuv420p"}
		if segmentType == "fmp4" {
			codecs = []string{"h264", "hevc"}
			pixFmts = []string{"yuv420p", "yuv420p10le"}
		}
		return VideoCopyConfig{
			Mode:                VideoCopyModePermissive,
			AllowedCodecs:       codecs,
			AllowedPixFmts:      pixFmts,
			RequireProgressive:  false,
			AllowedProfiles:     []string{},
			MaxLevel:            51,
			RequireX264Header:   false,
			RequireVBV:          false,
			RejectOpenGOP:       false,
			EnforceKeyint:       false,
			MaxKeyintMultiplier: 2.0,
		}, true
	case VideoCopyModeAlways:
		return VideoCopyConfig{
			Mode:                VideoCopyModeAlways,
			AllowedCodecs:       []string{"h264"},
			AllowedPixFmts:      []string{},
			RequireProgressive:  false,
			AllowedProfiles:     []string{},
			MaxLevel:            0,
			RequireX264Header:   false,
			RequireVBV:          false,
			RejectOpenGOP:       false,
			EnforceKeyint:       false,
			MaxKeyintMultiplier: 1.0,
		}, true
	case VideoCopyModeNever:
		return VideoCopyConfig{
			Mode:                VideoCopyModeNever,
			AllowedCodecs:       []string{},
			AllowedPixFmts:      []string{},
			RequireProgressive:  false,
			AllowedProfiles:     []string{},
			MaxLevel:            0,
			RequireX264Header:   false,
			RequireVBV:          false,
			RejectOpenGOP:       false,
			EnforceKeyint:       false,
			MaxKeyintMultiplier: 1.0,
		}, true
	default:
		return VideoCopyConfig{}, false
	}
}

// VideoCopyPresets returns preset metadata for the Admin UI.
func VideoCopyPresets(segmentType string) []VideoCopyPresetInfo {
	strictCfg, _ := VideoCopyPreset(VideoCopyModeStrict, segmentType)
	balancedCfg, _ := VideoCopyPreset(VideoCopyModeBalanced, segmentType)
	permissiveCfg, _ := VideoCopyPreset(VideoCopyModePermissive, segmentType)
	alwaysCfg, _ := VideoCopyPreset(VideoCopyModeAlways, segmentType)
	neverCfg, _ := VideoCopyPreset(VideoCopyModeNever, segmentType)

	return []VideoCopyPresetInfo{
		{
			Mode:        VideoCopyModeStrict,
			Label:       "Strict (Smart TVs)",
			Description: "Requires H.264 yuv420p, progressive, profile <= High, level <= 4.2, x264 SEI header with VBV, closed GOP, and exact segment keyframe cadence.",
			Config:      strictCfg,
		},
		{
			Mode:        VideoCopyModeBalanced,
			Label:       "Balanced",
			Description: "Requires H.264 yuv420p, progressive, profile <= High, level <= 4.2. Skips x264 SEI/VBV checks so hardware-encoded H.264 can remux; allows keyint up to 2x segment length.",
			Config:      balancedCfg,
		},
		{
			Mode:        VideoCopyModePermissive,
			Label:       "Permissive (Fast Remux)",
			Description: "Copies H.264 (and HEVC when fMP4 is active) up to level 5.1 without x264, VBV, or keyframe-interval checks.",
			Config:      permissiveCfg,
		},
		{
			Mode:        VideoCopyModeAlways,
			Label:       "Always Copy",
			Description: "Stream-copies whenever the video codec is in allowed_codecs. Best for pre-curated libraries.",
			Config:      alwaysCfg,
		},
		{
			Mode:        VideoCopyModeNever,
			Label:       "Always Re-encode",
			Description: "Never stream-copies video; always re-encodes with the configured video encoder for uniform output.",
			Config:      neverCfg,
		},
	}
}

// Normalize fills defaults and expands named video_copy presets so stored and
// runtime configs always have consistent effective fields.
func (c *FFmpegConfig) Normalize() {
	c.HLS.SegmentType = strings.ToLower(strings.TrimSpace(c.HLS.SegmentType))
	if c.HLS.SegmentType == "" {
		c.HLS.SegmentType = "fmp4"
	}
	c.HLS.PlaylistType = strings.ToLower(strings.TrimSpace(c.HLS.PlaylistType))
	if c.HLS.PlaylistType == "" {
		c.HLS.PlaylistType = "vod"
	}

	c.VideoCopy.Mode = strings.ToLower(strings.TrimSpace(c.VideoCopy.Mode))
	if c.VideoCopy.Mode == "" {
		c.VideoCopy.Mode = VideoCopyModeStrict
	}
	if c.VideoCopy.Mode != VideoCopyModeCustom {
		if preset, ok := VideoCopyPreset(c.VideoCopy.Mode, c.HLS.SegmentType); ok {
			// In "always" mode, preserve caller's explicit allowed_codecs if provided.
			if c.VideoCopy.Mode == VideoCopyModeAlways && len(c.VideoCopy.AllowedCodecs) > 0 {
				preset.AllowedCodecs = normalizeLowerSlice(c.VideoCopy.AllowedCodecs)
			}
			c.VideoCopy = preset
		}
	} else {
		c.VideoCopy.AllowedCodecs = normalizeLowerSlice(c.VideoCopy.AllowedCodecs)
		c.VideoCopy.AllowedPixFmts = normalizeLowerSlice(c.VideoCopy.AllowedPixFmts)
		if c.VideoCopy.AllowedProfiles == nil {
			c.VideoCopy.AllowedProfiles = []string{}
		}
		if c.VideoCopy.EnforceKeyint && c.VideoCopy.MaxKeyintMultiplier == 0 {
			c.VideoCopy.MaxKeyintMultiplier = 1.0
		}
	}

	c.AudioCopy.Mode = strings.ToLower(strings.TrimSpace(c.AudioCopy.Mode))
	if c.AudioCopy.Mode == "" {
		c.AudioCopy.Mode = AudioCopyModeCompatible
	}
	c.AudioCopy.AllowedCodecs = normalizeLowerSlice(c.AudioCopy.AllowedCodecs)
	if c.AudioCopy.Mode == AudioCopyModeCompatible && len(c.AudioCopy.AllowedCodecs) == 0 {
		c.AudioCopy.AllowedCodecs = []string{"aac"}
	}

	c.VideoEncode.HWAccel = strings.ToLower(strings.TrimSpace(c.VideoEncode.HWAccel))
	if c.VideoEncode.HWAccel == "" {
		c.VideoEncode.HWAccel = HWAccelNone
	}
	c.VideoEncode.Codec = strings.ToLower(strings.TrimSpace(c.VideoEncode.Codec))
	if c.VideoEncode.Codec == "" {
		if mapped, ok := hwaccelToCodec[c.VideoEncode.HWAccel]; ok {
			c.VideoEncode.Codec = mapped
		} else {
			c.VideoEncode.Codec = "libx264"
		}
	}
	c.VideoEncode.Preset = strings.ToLower(strings.TrimSpace(c.VideoEncode.Preset))
	if c.VideoEncode.Preset == "" {
		c.VideoEncode.Preset = "veryfast"
	}
	if c.VideoEncode.CRF == 0 {
		c.VideoEncode.CRF = 23
	}
	c.VideoEncode.PixFmt = strings.ToLower(strings.TrimSpace(c.VideoEncode.PixFmt))
	if c.VideoEncode.PixFmt == "" {
		c.VideoEncode.PixFmt = "yuv420p"
	}
	c.VideoEncode.Profile = strings.ToLower(strings.TrimSpace(c.VideoEncode.Profile))
	c.VideoEncode.Level = strings.TrimSpace(c.VideoEncode.Level)
	c.VideoEncode.Maxrate = strings.TrimSpace(c.VideoEncode.Maxrate)
	c.VideoEncode.Bufsize = strings.TrimSpace(c.VideoEncode.Bufsize)

	c.AudioEncode.Codec = strings.ToLower(strings.TrimSpace(c.AudioEncode.Codec))
	if c.AudioEncode.Codec == "" {
		c.AudioEncode.Codec = "aac"
	}
	c.AudioEncode.Bitrate = strings.ToLower(strings.TrimSpace(c.AudioEncode.Bitrate))
	if c.AudioEncode.Bitrate == "" {
		c.AudioEncode.Bitrate = "128k"
	}

	c.Subtitles.ImageSubtitlePolicy = strings.ToLower(strings.TrimSpace(c.Subtitles.ImageSubtitlePolicy))
	if c.Subtitles.ImageSubtitlePolicy == "" {
		c.Subtitles.ImageSubtitlePolicy = ImageSubtitlePolicySkipWarn
	}

	if c.AdaptiveStreaming.Rungs == nil {
		c.AdaptiveStreaming.Rungs = []ABRRung{}
	}
	for i := range c.AdaptiveStreaming.Rungs {
		c.AdaptiveStreaming.Rungs[i].Name = strings.TrimSpace(c.AdaptiveStreaming.Rungs[i].Name)
		if c.AdaptiveStreaming.Rungs[i].Name == "" && c.AdaptiveStreaming.Rungs[i].Height > 0 {
			c.AdaptiveStreaming.Rungs[i].Name = fmt.Sprintf("%dp", c.AdaptiveStreaming.Rungs[i].Height)
		}
		c.AdaptiveStreaming.Rungs[i].VideoBitrate = strings.TrimSpace(c.AdaptiveStreaming.Rungs[i].VideoBitrate)
		c.AdaptiveStreaming.Rungs[i].AudioBitrate = strings.ToLower(strings.TrimSpace(c.AdaptiveStreaming.Rungs[i].AudioBitrate))
	}
}

// Validate enforces strict Go allowlists across every field so no untrusted
// or arbitrary CLI flags can ever reach ffmpeg.
func (c FFmpegConfig) Validate() error {
	// HLS
	if c.HLS.SegmentTime < 2 || c.HLS.SegmentTime > 30 {
		return fmt.Errorf("hls.segment_time must be between 2 and 30 (got %d)", c.HLS.SegmentTime)
	}
	if c.HLS.SegmentType != "fmp4" && c.HLS.SegmentType != "mpegts" {
		return fmt.Errorf("hls.segment_type must be fmp4 or mpegts (got %q)", c.HLS.SegmentType)
	}
	if c.HLS.PlaylistType != "vod" && c.HLS.PlaylistType != "event" {
		return fmt.Errorf("hls.playlist_type must be vod or event (got %q)", c.HLS.PlaylistType)
	}
	if c.HLS.ListSize < 0 || c.HLS.ListSize > 1000 {
		return fmt.Errorf("hls.list_size must be between 0 and 1000 (got %d)", c.HLS.ListSize)
	}

	// VideoCopy
	switch c.VideoCopy.Mode {
	case VideoCopyModeStrict, VideoCopyModeBalanced, VideoCopyModePermissive, VideoCopyModeAlways, VideoCopyModeNever, VideoCopyModeCustom:
	default:
		return fmt.Errorf("video_copy.mode must be one of strict, balanced, permissive, always, never, custom (got %q)", c.VideoCopy.Mode)
	}
	if c.VideoCopy.Mode != VideoCopyModeNever {
		if len(c.VideoCopy.AllowedCodecs) == 0 {
			return fmt.Errorf("video_copy.allowed_codecs must not be empty when mode is %q", c.VideoCopy.Mode)
		}
		for _, codec := range c.VideoCopy.AllowedCodecs {
			if !allowedVideoCopyCodecs[codec] {
				return fmt.Errorf("unsupported video_copy.allowed_codecs entry %q", codec)
			}
			if codec == "hevc" && c.HLS.SegmentType == "mpegts" {
				return fmt.Errorf("hevc video stream copy requires hls.segment_type=fmp4")
			}
		}
	}
	for _, pf := range c.VideoCopy.AllowedPixFmts {
		if !allowedPixFmts[pf] {
			return fmt.Errorf("unsupported video_copy.allowed_pix_fmts entry %q", pf)
		}
	}
	for _, prof := range c.VideoCopy.AllowedProfiles {
		if !allowedH264Profiles[prof] {
			return fmt.Errorf("unsupported video_copy.allowed_profiles entry %q", prof)
		}
	}
	if c.VideoCopy.MaxLevel < 0 || c.VideoCopy.MaxLevel > 62 {
		return fmt.Errorf("video_copy.max_level must be between 0 and 62 (got %d)", c.VideoCopy.MaxLevel)
	}
	if c.VideoCopy.EnforceKeyint && (c.VideoCopy.MaxKeyintMultiplier < 0.5 || c.VideoCopy.MaxKeyintMultiplier > 10.0) {
		return fmt.Errorf("video_copy.max_keyint_multiplier must be between 0.5 and 10.0 (got %v)", c.VideoCopy.MaxKeyintMultiplier)
	}

	// AudioCopy
	switch c.AudioCopy.Mode {
	case AudioCopyModeCompatible, AudioCopyModeNever:
	default:
		return fmt.Errorf("audio_copy.mode must be copy_compatible or never (got %q)", c.AudioCopy.Mode)
	}
	if c.AudioCopy.Mode == AudioCopyModeCompatible {
		if len(c.AudioCopy.AllowedCodecs) == 0 {
			return fmt.Errorf("audio_copy.allowed_codecs must not be empty when mode is copy_compatible")
		}
		for _, codec := range c.AudioCopy.AllowedCodecs {
			if !allowedAudioCopyCodecs[codec] {
				return fmt.Errorf("unsupported audio_copy.allowed_codecs entry %q", codec)
			}
			if codec == "mp3" && c.HLS.SegmentType == "fmp4" {
				return fmt.Errorf("mp3 audio stream copy is incompatible with hls.segment_type=fmp4")
			}
		}
	}
	if !allowedAudioChannels[c.AudioCopy.MaxChannels] {
		return fmt.Errorf("audio_copy.max_channels must be one of 0, 1, 2, 6, 8 (got %d)", c.AudioCopy.MaxChannels)
	}

	// VideoEncode
	expectedCodec, ok := hwaccelToCodec[c.VideoEncode.HWAccel]
	if !ok {
		return fmt.Errorf("video_encode.hwaccel must be one of none, vaapi, nvenc, qsv, videotoolbox (got %q)", c.VideoEncode.HWAccel)
	}
	if c.VideoEncode.Codec != expectedCodec {
		return fmt.Errorf("video_encode.codec %q does not match hwaccel %q (expected %q)", c.VideoEncode.Codec, c.VideoEncode.HWAccel, expectedCodec)
	}
	if !allowedPresets[c.VideoEncode.Preset] {
		return fmt.Errorf("unsupported video_encode.preset %q", c.VideoEncode.Preset)
	}
	if c.VideoEncode.CRF < 14 || c.VideoEncode.CRF > 35 {
		return fmt.Errorf("video_encode.crf must be between 14 and 35 (got %d)", c.VideoEncode.CRF)
	}
	if c.VideoEncode.PixFmt != "yuv420p" {
		return fmt.Errorf("video_encode.pix_fmt must be yuv420p (got %q)", c.VideoEncode.PixFmt)
	}
	if !allowedEncodeProfiles[c.VideoEncode.Profile] {
		return fmt.Errorf("unsupported video_encode.profile %q", c.VideoEncode.Profile)
	}
	if !allowedEncodeLevels[c.VideoEncode.Level] {
		return fmt.Errorf("unsupported video_encode.level %q", c.VideoEncode.Level)
	}
	if c.VideoEncode.Maxrate != "" && !reRateCap.MatchString(c.VideoEncode.Maxrate) {
		return fmt.Errorf("invalid video_encode.maxrate %q (expected e.g. 5000k or 5M)", c.VideoEncode.Maxrate)
	}
	if c.VideoEncode.Bufsize != "" && !reRateCap.MatchString(c.VideoEncode.Bufsize) {
		return fmt.Errorf("invalid video_encode.bufsize %q (expected e.g. 10000k or 10M)", c.VideoEncode.Bufsize)
	}
	if c.VideoEncode.Maxrate != "" && c.VideoEncode.Bufsize == "" {
		return fmt.Errorf("video_encode.bufsize is required when video_encode.maxrate is set")
	}
	if c.VideoEncode.Threads < 0 || c.VideoEncode.Threads > 64 {
		return fmt.Errorf("video_encode.threads must be between 0 and 64 (got %d)", c.VideoEncode.Threads)
	}

	// AudioEncode
	if c.AudioEncode.Codec != "aac" {
		return fmt.Errorf("audio_encode.codec must be aac (got %q)", c.AudioEncode.Codec)
	}
	if !allowedAudioBitrates[c.AudioEncode.Bitrate] {
		return fmt.Errorf("unsupported audio_encode.bitrate %q", c.AudioEncode.Bitrate)
	}
	if !allowedEncodeAudioChannels[c.AudioEncode.Channels] {
		return fmt.Errorf("audio_encode.channels must be one of 0, 1, 2, 6 (got %d)", c.AudioEncode.Channels)
	}

	// Subtitles
	if c.Subtitles.ImageSubtitlePolicy != ImageSubtitlePolicySkipWarn && c.Subtitles.ImageSubtitlePolicy != ImageSubtitlePolicyIgnore {
		return fmt.Errorf("subtitles.image_subtitle_policy must be skip_warn or ignore (got %q)", c.Subtitles.ImageSubtitlePolicy)
	}

	// AdaptiveStreaming
	if c.AdaptiveStreaming.Enabled {
		if len(c.AdaptiveStreaming.Rungs) < 1 || len(c.AdaptiveStreaming.Rungs) > 5 {
			return fmt.Errorf("adaptive_streaming.rungs must contain 1 to 5 rungs when enabled (got %d)", len(c.AdaptiveStreaming.Rungs))
		}
	}
	prevHeight := 0
	for i, rung := range c.AdaptiveStreaming.Rungs {
		if !allowedRungHeights[rung.Height] {
			return fmt.Errorf("adaptive_streaming.rungs[%d].height %d is not allowed (use 2160, 1440, 1080, 720, 480, or 360)", i, rung.Height)
		}
		if prevHeight != 0 && rung.Height >= prevHeight {
			return fmt.Errorf("adaptive_streaming.rungs must be strictly descending by height (got %d after %d)", rung.Height, prevHeight)
		}
		prevHeight = rung.Height
		if !reRungBitrate.MatchString(rung.VideoBitrate) {
			return fmt.Errorf("adaptive_streaming.rungs[%d].video_bitrate %q is invalid (expected e.g. 2800k or 5M)", i, rung.VideoBitrate)
		}
		if !allowedAudioBitrates[rung.AudioBitrate] {
			return fmt.Errorf("adaptive_streaming.rungs[%d].audio_bitrate %q is unsupported", i, rung.AudioBitrate)
		}
	}

	return nil
}

func normalizeLowerSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.ToLower(strings.TrimSpace(s))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
