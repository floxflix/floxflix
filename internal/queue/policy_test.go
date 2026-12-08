package queue

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/database"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/repository"
)

func writeFakeVideoWithX264Header(t *testing.T, header string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "sample.mp4")
	var data []byte
	data = append(data, []byte{0x00, 0x00, 0x00, 0x18}...)
	if header != "" {
		data = append(data, []byte(header)...)
		data = append(data, 0x00)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return p
}

func TestIsSafeToCopyVideo_PresetsAndABR(t *testing.T) {
	strictFile := writeFakeVideoWithX264Header(t, "x264 - core 164 - options: cabac=1 keyint=240 open_gop=0 interlaced=0 vbv_maxrate=5000 vbv_bufsize=10000")
	hwFile := writeFakeVideoWithX264Header(t, "") // e.g. NVENC / VideoToolbox (no x264 SEI)
	longKeyintFile := writeFakeVideoWithX264Header(t, "x264 - core 164 - options: keyint=400 open_gop=0 interlaced=0 vbv_maxrate=5000 vbv_bufsize=10000")

	h264Info := mediaInfo{
		VideoCodec:   "h264",
		PixFmt:       "yuv420p",
		VideoProfile: "High",
		Level:        41,
		FieldOrder:   "progressive",
		FrameRate:    24.0,
	}
	hevc10Info := mediaInfo{
		VideoCodec:   "hevc",
		PixFmt:       "yuv420p10le",
		VideoProfile: "Main 10",
		Level:        50,
		FieldOrder:   "progressive",
		FrameRate:    24.0,
	}

	makeCfg := func(mode, segType string, abr, allowSourceCopy bool) models.FFmpegConfig {
		c := models.DefaultFFmpegConfig(10, segType, 0)
		c.VideoCopy.Mode = mode
		c.AdaptiveStreaming.Enabled = abr
		c.AdaptiveStreaming.AllowSourceRungCopy = allowSourceCopy
		c.Normalize()
		return c
	}

	tests := []struct {
		name string
		file string
		info mediaInfo
		cfg  models.FFmpegConfig
		want bool
	}{
		{"strict accepts compliant x264", strictFile, h264Info, makeCfg(models.VideoCopyModeStrict, "fmp4", false, false), true},
		{"strict rejects HW encode without x264 header", hwFile, h264Info, makeCfg(models.VideoCopyModeStrict, "fmp4", false, false), false},
		{"strict rejects long keyint", longKeyintFile, h264Info, makeCfg(models.VideoCopyModeStrict, "fmp4", false, false), false},
		{"balanced accepts HW encode without x264 header", hwFile, h264Info, makeCfg(models.VideoCopyModeBalanced, "fmp4", false, false), true},
		{"balanced accepts 1.67x keyint (<= 2.0x)", longKeyintFile, h264Info, makeCfg(models.VideoCopyModeBalanced, "fmp4", false, false), true},
		{"balanced rejects HEVC", hwFile, hevc10Info, makeCfg(models.VideoCopyModeBalanced, "fmp4", false, false), false},
		{"permissive accepts HEVC 10-bit on fmp4", hwFile, hevc10Info, makeCfg(models.VideoCopyModePermissive, "fmp4", false, false), true},
		{"permissive rejects HEVC on mpegts", hwFile, hevc10Info, makeCfg(models.VideoCopyModePermissive, "mpegts", false, false), false},
		{"always accepts matching codec", hwFile, h264Info, makeCfg(models.VideoCopyModeAlways, "fmp4", false, false), true},
		{"never rejects even strict x264", strictFile, h264Info, makeCfg(models.VideoCopyModeNever, "fmp4", false, false), false},
		{"ABR enabled forces re-encode by default", strictFile, h264Info, makeCfg(models.VideoCopyModeStrict, "fmp4", true, false), false},
		{"ABR with allow_source_rung_copy accepts strict GOP", strictFile, h264Info, makeCfg(models.VideoCopyModeBalanced, "fmp4", true, true), true},
		{"ABR with allow_source_rung_copy rejects loose GOP", longKeyintFile, h264Info, makeCfg(models.VideoCopyModeBalanced, "fmp4", true, true), false},
		{"ABR with allow_source_rung_copy rejects missing x264 SEI", hwFile, h264Info, makeCfg(models.VideoCopyModeBalanced, "fmp4", true, true), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isSafeToCopyVideo(tt.file, tt.info, tt.cfg); got != tt.want {
				t.Fatalf("isSafeToCopyVideo() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsSafeToCopyAudio(t *testing.T) {
	cfg := models.DefaultFFmpegConfig(10, "fmp4", 0)

	if !isSafeToCopyAudio(mediaInfo{AudioCodec: "aac", AudioChannels: 6}, cfg) {
		t.Fatalf("expected 6ch AAC copy when max_channels=0")
	}

	cfg.AudioCopy.MaxChannels = 2
	if isSafeToCopyAudio(mediaInfo{AudioCodec: "aac", AudioChannels: 6}, cfg) {
		t.Fatalf("expected 6ch AAC rejected when max_channels=2")
	}
	if !isSafeToCopyAudio(mediaInfo{AudioCodec: "aac", AudioChannels: 2}, cfg) {
		t.Fatalf("expected 2ch AAC accepted when max_channels=2")
	}

	cfg.AudioCopy.Mode = models.AudioCopyModeNever
	if isSafeToCopyAudio(mediaInfo{AudioCodec: "aac", AudioChannels: 2}, cfg) {
		t.Fatalf("expected audio copy disabled when mode=never")
	}

	// MP3 safety: blocked on fmp4, allowed on mpegts when allowlisted
	mp3Cfg := models.DefaultFFmpegConfig(10, "fmp4", 0)
	mp3Cfg.AudioCopy.AllowedCodecs = []string{"aac", "mp3"}
	if isSafeToCopyAudio(mediaInfo{AudioCodec: "mp3", AudioChannels: 2}, mp3Cfg) {
		t.Fatalf("mp3 must not copy into fmp4")
	}
	mp3Cfg.HLS.SegmentType = "mpegts"
	if !isSafeToCopyAudio(mediaInfo{AudioCodec: "mp3", AudioChannels: 2}, mp3Cfg) {
		t.Fatalf("mp3 should copy into mpegts when allowlisted")
	}
}

func TestBuildFFmpegArgs(t *testing.T) {
	cfg := models.DefaultFFmpegConfig(8, "fmp4", 0)
	cfg.VideoEncode.Preset = "fast"
	cfg.VideoEncode.CRF = 20
	cfg.VideoEncode.Profile = "high"
	cfg.VideoEncode.Level = "4.1"
	cfg.VideoEncode.Maxrate = "5M"
	cfg.VideoEncode.Bufsize = "10M"
	cfg.VideoEncode.Threads = 4
	cfg.AudioEncode.Bitrate = "192k"
	cfg.AudioEncode.Channels = 2

	args := BuildFFmpegArgs(cfg, "/in/video.mkv", "/out", "index", mediaInfo{VideoCodec: "hevc", AudioCodec: "ac3"}, false, false)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-c:v libx264",
		"-preset fast",
		"-crf 20",
		"-profile:v high",
		"-level:v 4.1",
		"-maxrate 5M -bufsize 10M",
		"-threads 4",
		"-force_key_frames expr:gte(t,n_forced*8)",
		"-c:a aac -b:a 192k -ac 2",
		"-hls_time 8",
		"-hls_segment_type fmp4",
		"-hls_playlist_type vod",
		"-hls_flags independent_segments",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("transcode args missing %q in: %s", want, joined)
		}
	}

	// Copy path on mpegts includes h264_mp4toannexb
	tsCfg := models.DefaultFFmpegConfig(10, "mpegts", 0)
	copyArgs := BuildFFmpegArgs(tsCfg, "/in/video.mp4", "/out", "index", mediaInfo{VideoCodec: "h264", AudioCodec: "aac"}, true, true)
	if !slices.Contains(copyArgs, "h264_mp4toannexb") {
		t.Errorf("expected h264_mp4toannexb in mpegts copy args: %v", copyArgs)
	}
}

func TestFFmpegConfigValidate(t *testing.T) {
	valid := models.DefaultFFmpegConfig(10, "fmp4", 0)
	if err := valid.Validate(); err != nil {
		t.Fatalf("default config should be valid: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*models.FFmpegConfig)
	}{
		{"invalid crf", func(c *models.FFmpegConfig) { c.VideoEncode.CRF = 99 }},
		{"injection in preset", func(c *models.FFmpegConfig) { c.VideoEncode.Preset = "fast; rm -rf /" }},
		{"hwaccel codec mismatch", func(c *models.FFmpegConfig) { c.VideoEncode.HWAccel = models.HWAccelNVENC; c.VideoEncode.Codec = "libx264" }},
		{"maxrate without bufsize", func(c *models.FFmpegConfig) { c.VideoEncode.Maxrate = "5M"; c.VideoEncode.Bufsize = "" }},
		{"hevc on mpegts", func(c *models.FFmpegConfig) {
			c.HLS.SegmentType = "mpegts"
			c.VideoCopy.Mode = models.VideoCopyModeCustom
			c.VideoCopy.AllowedCodecs = []string{"hevc"}
		}},
		{"mp3 copy on fmp4", func(c *models.FFmpegConfig) {
			c.HLS.SegmentType = "fmp4"
			c.AudioCopy.AllowedCodecs = []string{"mp3"}
		}},
		{"abr enabled without rungs", func(c *models.FFmpegConfig) {
			c.AdaptiveStreaming.Enabled = true
			c.AdaptiveStreaming.Rungs = nil
		}},
		{"abr rungs not descending", func(c *models.FFmpegConfig) {
			c.AdaptiveStreaming.Enabled = true
			c.AdaptiveStreaming.Rungs = []models.ABRRung{
				{Name: "720p", Height: 720, VideoBitrate: "2800k", AudioBitrate: "128k"},
				{Name: "1080p", Height: 1080, VideoBitrate: "5000k", AudioBitrate: "128k"},
			}
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := models.DefaultFFmpegConfig(10, "fmp4", 0)
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestPersistentQueueAndResolveSettings(t *testing.T) {
	ctx := context.Background()
	db, err := database.OpenSQLite(ctx, filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer db.Close()

	repos := repository.New(db)
	serverCfg := &config.Config{
		UploadFolder:   t.TempDir(),
		HLSSegmentTime: 6,
		HLSSegmentType: "fmp4",
		HLSListSize:    0,
	}

	// Default resolution picks up server env HLS defaults
	resolved, source, _ := ResolveFFmpegConfig(ctx, repos.Settings, serverCfg)
	if source != "default" || resolved.HLS.SegmentTime != 6 || resolved.VideoCopy.Mode != models.VideoCopyModeStrict {
		t.Fatalf("default ResolveFFmpegConfig = (%+v, %q)", resolved, source)
	}

	// Persisting custom config overrides defaults
	custom := models.DefaultFFmpegConfig(10, "fmp4", 0)
	custom.VideoCopy.Mode = models.VideoCopyModeBalanced
	custom.AdaptiveStreaming.Enabled = true
	custom.Normalize()
	raw, _ := json.Marshal(custom)
	if err := repos.Settings.Upsert(ctx, &models.AppSetting{
		Key:   models.SettingKeyFFmpegConfig,
		Value: raw,
	}); err != nil {
		t.Fatalf("Upsert setting: %v", err)
	}

	resolved, source, _ = ResolveFFmpegConfig(ctx, repos.Settings, serverCfg)
	if source != "database" || resolved.VideoCopy.Mode != models.VideoCopyModeBalanced || !resolved.AdaptiveStreaming.Enabled {
		t.Fatalf("db ResolveFFmpegConfig = (%+v, %q)", resolved, source)
	}

	// Persistent queue: Add, Info, Startup orphan reset, Cleanup
	movie := &models.CatalogItem{Title: "Queue Movie", Type: "movie", Status: "In-Progress"}
	if err := repos.Catalog.Create(ctx, movie); err != nil {
		t.Fatalf("Create movie: %v", err)
	}

	// Seed an orphaned processing job and a completed job
	claimedAt := time.Now().UTC().Add(-time.Hour)
	completedAt := time.Now().UTC().Add(-30 * time.Minute)
	if err := repos.ConversionJobs.Enqueue(ctx, &models.ConversionJob{
		CatalogItemID: movie.ID,
		ContentType:   "movie",
		InputPath:     "/tmp/orphan.mkv",
		OutputDir:     "movies/orphan",
		OutputName:    "index",
		Status:        models.ConversionJobStatusProcessing,
		WorkerID:      "crashed-worker",
		ClaimedAt:     &claimedAt,
	}); err != nil {
		t.Fatalf("Enqueue orphan: %v", err)
	}
	if err := repos.ConversionJobs.Enqueue(ctx, &models.ConversionJob{
		CatalogItemID: movie.ID,
		ContentType:   "movie",
		InputPath:     "/tmp/done.mkv",
		OutputDir:     "movies/done",
		OutputName:    "index",
		Status:        models.ConversionJobStatusCompleted,
		CompletedAt:   &completedAt,
	}); err != nil {
		t.Fatalf("Enqueue completed: %v", err)
	}

	q := New(repos.Catalog, serverCfg, WithJobRepository(repos.ConversionJobs), WithSettingsRepository(repos.Settings))
	q.Add(Job{
		UUID:        movie.ID,
		ContentType: "movie",
		InputPath:   "/tmp/new.mkv",
		OutputDir:   "movies/new",
		OutputName:  "index",
	})

	info := q.Info()
	if info["total"] != 3 || info["pending"] != 1 || info["processing"] != 1 || info["completed"] != 1 {
		t.Fatalf("unexpected queue Info before cleanup: %+v", info)
	}

	removed := q.Cleanup()
	if removed != 1 {
		t.Fatalf("Cleanup() = %d, want 1", removed)
	}

	// Verify ResetOrphaned resets the crashed processing job
	n, err := repos.ConversionJobs.ResetOrphaned(ctx, time.Time{})
	if err != nil || n != 1 {
		t.Fatalf("ResetOrphaned = (%d, %v), want (1, nil)", n, err)
	}
}
