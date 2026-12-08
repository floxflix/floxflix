package queue

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/floxflix/floxflix/internal/storage"
)

type JobStatus string

const (
	StatusPending    JobStatus = "pending"
	StatusProcessing JobStatus = "processing"
	StatusCompleted  JobStatus = "completed"
	StatusFailed     JobStatus = "failed"
	StatusCancelled  JobStatus = "cancelled"
)

type Job struct {
	ID              string     `json:"id,omitempty"`
	UUID            string     `json:"uuid"`
	InputPath       string     `json:"input_path"`
	OutputDir       string     `json:"output_dir"`
	OutputName      string     `json:"output_name"`
	ContentType     string     `json:"content_type"` // "movie" or "tvshow"
	ThumbailPath    string     `json:"thumbail_path"`
	DurationSeconds float64    `json:"duration_seconds,omitempty"`
	Season          int        `json:"season,omitempty"`
	Episode         int        `json:"episode,omitempty"`
	Status          JobStatus  `json:"status"`
	ProgressPercent float64    `json:"progress_percent,omitempty"`
	Attempts        int        `json:"attempts,omitempty"`
	MaxAttempts     int        `json:"max_attempts,omitempty"`
	Source          string     `json:"source,omitempty"`
	WorkerID        string     `json:"worker_id,omitempty"`
	Error           string     `json:"error,omitempty"`
	QueuedAt        time.Time  `json:"queued_at"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
}

// Option customizes a ConversionQueue created with New.
type Option func(*ConversionQueue)

// WithJobRepository backs the queue with the persistent conversion_jobs table.
func WithJobRepository(repo repository.ConversionJobRepository) Option {
	return func(q *ConversionQueue) {
		q.jobRepo = repo
	}
}

// WithSettingsRepository loads runtime FFmpeg & canCopy settings from app_settings.
func WithSettingsRepository(repo repository.SettingsRepository) Option {
	return func(q *ConversionQueue) {
		q.settingsRepo = repo
	}
}

// WithWorkerID overrides the worker identifier recorded when claiming jobs.
func WithWorkerID(id string) Option {
	return func(q *ConversionQueue) {
		if id != "" {
			q.workerID = id
		}
	}
}

type ConversionQueue struct {
	mu           sync.Mutex
	jobs         []Job // in-memory fallback when jobRepo is nil
	running      bool
	stopCh       chan struct{}
	wakeCh       chan struct{}
	catalog      repository.CatalogRepository
	jobRepo      repository.ConversionJobRepository
	settingsRepo repository.SettingsRepository
	workerID     string
	cfg          *config.Config
}

func New(catalog repository.CatalogRepository, cfg *config.Config, opts ...Option) *ConversionQueue {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "worker"
	}
	q := &ConversionQueue{
		catalog:  catalog,
		cfg:      cfg,
		workerID: fmt.Sprintf("%s-%d", hostname, os.Getpid()),
		wakeCh:   make(chan struct{}, 1),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(q)
		}
	}
	return q
}

func (q *ConversionQueue) signalWake() {
	select {
	case q.wakeCh <- struct{}{}:
	default:
	}
}

func (q *ConversionQueue) Add(job Job) {
	if q.jobRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		modelJob := toModelConversionJob(job)
		if err := q.jobRepo.Enqueue(ctx, modelJob); err != nil {
			log.Printf("Failed to persist conversion job for %s: %v", job.UUID, err)
			return
		}
		q.signalWake()
		return
	}

	q.mu.Lock()
	job.Status = StatusPending
	job.QueuedAt = time.Now().UTC()
	q.jobs = append(q.jobs, job)
	q.mu.Unlock()
	q.signalWake()
}

func (q *ConversionQueue) Start() {
	q.mu.Lock()
	if q.running {
		q.mu.Unlock()
		return
	}
	q.running = true
	q.stopCh = make(chan struct{})
	stopCh := q.stopCh
	q.mu.Unlock()

	if q.jobRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if n, err := q.jobRepo.ResetOrphaned(ctx, time.Time{}); err != nil {
			log.Printf("Failed to reset orphaned conversion jobs on startup: %v", err)
		} else if n > 0 {
			log.Printf("Reset %d orphaned conversion job(s) back to pending", n)
		}
		cancel()
	}

	go q.processLoop(stopCh)
}

// Stop signals the background worker loop to exit cleanly.
func (q *ConversionQueue) Stop() {
	q.mu.Lock()
	if !q.running {
		q.mu.Unlock()
		return
	}
	q.running = false
	close(q.stopCh)
	q.mu.Unlock()
}

func (q *ConversionQueue) Info() map[string]any {
	q.mu.Lock()
	running := q.running
	q.mu.Unlock()

	var jobs []Job
	if q.jobRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows, err := q.jobRepo.List(ctx, "")
		if err != nil {
			log.Printf("Failed to list conversion jobs: %v", err)
			jobs = []Job{}
		} else {
			jobs = make([]Job, len(rows))
			for i := range rows {
				jobs[i] = fromModelConversionJob(rows[i])
			}
		}
	} else {
		q.mu.Lock()
		jobs = make([]Job, len(q.jobs))
		copy(jobs, q.jobs)
		q.mu.Unlock()
	}

	pending, processing, completed, failed, cancelled := 0, 0, 0, 0, 0
	for _, j := range jobs {
		switch j.Status {
		case StatusPending:
			pending++
		case StatusProcessing:
			processing++
		case StatusCompleted:
			completed++
		case StatusFailed:
			failed++
		case StatusCancelled:
			cancelled++
		}
	}

	return map[string]any{
		"running":    running,
		"total":      len(jobs),
		"pending":    pending,
		"processing": processing,
		"completed":  completed,
		"failed":     failed,
		"cancelled":  cancelled,
		"jobs":       jobs,
	}
}

func (q *ConversionQueue) Cleanup() int {
	if q.jobRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		n, err := q.jobRepo.DeleteFinished(ctx, time.Time{})
		if err != nil {
			log.Printf("Failed to clean up finished conversion jobs: %v", err)
			return 0
		}
		return int(n)
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	var remaining []Job
	removed := 0
	for _, j := range q.jobs {
		if j.Status == StatusCompleted || j.Status == StatusFailed || j.Status == StatusCancelled {
			removed++
		} else {
			remaining = append(remaining, j)
		}
	}
	q.jobs = remaining
	return removed
}

func (q *ConversionQueue) processLoop(stopCh <-chan struct{}) {
	for {
		select {
		case <-stopCh:
			return
		default:
		}

		if q.jobRepo != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			claimed, err := q.jobRepo.ClaimNext(ctx, q.workerID)
			cancel()
			if err != nil {
				if !errors.Is(err, repository.ErrNotFound) {
					log.Printf("Conversion queue claim error: %v", err)
				}
				if !q.waitOrStop(stopCh, 2*time.Second) {
					return
				}
				continue
			}

			job := fromModelConversionJob(*claimed)
			procErr := q.processJob(&job)

			doneCtx, doneCancel := context.WithTimeout(context.Background(), 10*time.Second)
			if procErr != nil {
				if requeued, rErr := q.jobRepo.Retry(doneCtx, job.ID, procErr.Error()); rErr != nil {
					log.Printf("Failed to record job failure for %s: %v", job.ID, rErr)
				} else if requeued {
					log.Printf("Requeued conversion job %s (attempt %d/%d) after error: %v", job.ID, job.Attempts, job.MaxAttempts, procErr)
				}
			} else {
				if cErr := q.jobRepo.MarkCompleted(doneCtx, job.ID, job.DurationSeconds, job.ThumbailPath); cErr != nil {
					log.Printf("Failed to mark job %s completed: %v", job.ID, cErr)
				}
			}
			doneCancel()
			continue
		}

		// In-memory fallback loop
		q.mu.Lock()
		var job *Job
		for i := range q.jobs {
			if q.jobs[i].Status == StatusPending {
				q.jobs[i].Status = StatusProcessing
				cp := q.jobs[i]
				job = &cp
				break
			}
		}
		q.mu.Unlock()

		if job == nil {
			if !q.waitOrStop(stopCh, 2*time.Second) {
				return
			}
			continue
		}

		err := q.processJob(job)

		q.mu.Lock()
		now := time.Now().UTC()
		for i := range q.jobs {
			// One catalog item can have several jobs queued at once (an episode
			// per POST, or a whole season), so the UUID alone does not identify
			// the one that just finished.
			if q.jobs[i].UUID == job.UUID && q.jobs[i].Season == job.Season && q.jobs[i].Episode == job.Episode {
				if err != nil {
					q.jobs[i].Status = StatusFailed
					q.jobs[i].Error = err.Error()
				} else {
					q.jobs[i].Status = StatusCompleted
					q.jobs[i].DurationSeconds = job.DurationSeconds
					q.jobs[i].ThumbailPath = job.ThumbailPath
				}
				q.jobs[i].CompletedAt = &now
				break
			}
		}
		q.mu.Unlock()
	}
}

func (q *ConversionQueue) waitOrStop(stopCh <-chan struct{}, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-stopCh:
		return false
	case <-q.wakeCh:
		return true
	case <-timer.C:
		return true
	}
}

func toModelConversionJob(j Job) *models.ConversionJob {
	mj := &models.ConversionJob{
		ID:              j.ID,
		CatalogItemID:   j.UUID,
		ContentType:     j.ContentType,
		InputPath:       j.InputPath,
		OutputDir:       j.OutputDir,
		OutputName:      j.OutputName,
		ThumbnailPath:   j.ThumbailPath,
		DurationSeconds: j.DurationSeconds,
		Status:          string(j.Status),
		ProgressPercent: j.ProgressPercent,
		Attempts:        j.Attempts,
		MaxAttempts:     j.MaxAttempts,
		LastError:       j.Error,
		Source:          j.Source,
		WorkerID:        j.WorkerID,
		QueuedAt:        j.QueuedAt,
		CompletedAt:     j.CompletedAt,
	}
	if j.Season > 0 {
		s := j.Season
		mj.SeasonNumber = &s
	}
	if j.Episode > 0 {
		e := j.Episode
		mj.EpisodeNumber = &e
	}
	return mj
}

func fromModelConversionJob(m models.ConversionJob) Job {
	j := Job{
		ID:              m.ID,
		UUID:            m.CatalogItemID,
		InputPath:       m.InputPath,
		OutputDir:       m.OutputDir,
		OutputName:      m.OutputName,
		ContentType:     m.ContentType,
		ThumbailPath:    m.ThumbnailPath,
		DurationSeconds: m.DurationSeconds,
		Status:          JobStatus(m.Status),
		ProgressPercent: m.ProgressPercent,
		Attempts:        m.Attempts,
		MaxAttempts:     m.MaxAttempts,
		Source:          m.Source,
		WorkerID:        m.WorkerID,
		Error:           m.LastError,
		QueuedAt:        m.QueuedAt,
		CompletedAt:     m.CompletedAt,
	}
	if m.SeasonNumber != nil {
		j.Season = *m.SeasonNumber
	}
	if m.EpisodeNumber != nil {
		j.Episode = *m.EpisodeNumber
	}
	return j
}

// thumbnailSeekOffset picks ~10% into the title so the frame is past
// opening blacks/logos. Falls back to 5s when duration is unknown.
func thumbnailSeekOffset(duration time.Duration) time.Duration {
	if duration <= 0 {
		return 5 * time.Second
	}
	offset := time.Duration(float64(duration) * 0.1)
	// Keep the seek inside the file for very short clips.
	if offset >= duration {
		offset = duration / 10
		if offset <= 0 {
			offset = duration / 2
		}
	}
	return offset
}

// formatSeekTimestamp formats a duration as HH:MM:SS.mmm for ffmpeg -ss.
func formatSeekTimestamp(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalMs := d.Milliseconds()
	h := totalMs / 3_600_000
	m := (totalMs % 3_600_000) / 60_000
	s := (totalMs % 60_000) / 1000
	ms := totalMs % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms)
}

// thumbnailFFmpegArgs builds ffmpeg args with input seek (-ss before -i).
func thumbnailFFmpegArgs(inputPath, thumbnailPath string, duration time.Duration) []string {
	ss := formatSeekTimestamp(thumbnailSeekOffset(duration))
	return []string{
		"-y",
		"-ss", ss,
		"-i", inputPath,
		"-vframes", "1",
		thumbnailPath,
	}
}

func (q *ConversionQueue) processJob(job *Job) error {
	log.Printf("Processing conversion for %s: %s", job.UUID, job.InputPath)

	// Snapshot effective FFmpeg config for this job so live UI edits do not
	// mutate in-flight conversions.
	cfgCtx, cfgCancel := context.WithTimeout(context.Background(), 5*time.Second)
	ffCfg, _, _ := ResolveFFmpegConfig(cfgCtx, q.settingsRepo, q.cfg)
	cfgCancel()

	fullPath := storage.Resolve(q.cfg.UploadFolder, job.OutputDir)

	if err := os.MkdirAll(fullPath, 0755); err != nil {
		return fmt.Errorf("failed to create output dir: %w", err)
	}

	info := probeMedia(job.InputPath)

	thumbnailPath := filepath.Join(fullPath, storage.ThumbnailName)
	thumbCmd := exec.Command("ffmpeg", thumbnailFFmpegArgs(job.InputPath, thumbnailPath, info.Duration)...)
	if out, err := thumbCmd.CombinedOutput(); err != nil {
		log.Printf("Thumbnail generation warning: %v, output: %s", err, string(out))
	}
	job.ThumbailPath = filepath.Join(job.OutputDir, storage.ThumbnailName)

	canCopyVideo := isSafeToCopyVideo(job.InputPath, info, ffCfg)
	canCopyAudio := isSafeToCopyAudio(info, ffCfg)

	args := BuildFFmpegArgs(ffCfg, job.InputPath, fullPath, job.OutputName, info, canCopyVideo, canCopyAudio)
	cmd := exec.Command("ffmpeg", args...)

	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("ffmpeg conversion failed: %v, output: %s", err, string(out))
		// Job.Error is served by the queue info endpoint: keep the tail,
		// where ffmpeg says why it failed. The full output is logged above.
		return fmt.Errorf("ffmpeg conversion failed: %w, output: %s", err, ffmpegErrorTail(out))
	}

	outputPath := filepath.Join(fullPath, storage.PlaylistFile(job.OutputName))
	job.DurationSeconds = info.Duration.Seconds()
	if job.DurationSeconds <= 0 {
		if secs, err := PlaylistDurationSeconds(outputPath); err != nil {
			log.Printf("duration unknown for %s: %v", job.UUID, err)
		} else {
			job.DurationSeconds = secs
		}
	}

	// Remove original file unless keep_source is enabled.
	if !ffCfg.Pipeline.KeepSource {
		os.Remove(job.InputPath)
	}

	// Update catalog status
	q.updateCatalogStatus(job)

	log.Printf("Conversion completed for %s (copyVideo=%v, copyAudio=%v, mode=%s)", job.UUID, canCopyVideo, canCopyAudio, ffCfg.VideoCopy.Mode)
	return nil
}

func (q *ConversionQueue) updateCatalogStatus(job *Job) {
	if q.catalog == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	hlsPath := filepath.Join(job.OutputDir, storage.PlaylistFile(job.OutputName))

	if job.ContentType == "movie" {
		err := q.catalog.MarkMovieReady(ctx, job.UUID, hlsPath, job.ThumbailPath, job.DurationSeconds)
		if errors.Is(err, repository.ErrNotFound) {
			log.Printf("Warning: no catalog entry found for %s", job.UUID)
		} else if err != nil {
			log.Printf("catalog update failed for %s: %v", job.UUID, err)
		}
		return
	}

	err := q.catalog.MarkEpisodeReady(ctx, job.UUID, job.Season, job.Episode, hlsPath, job.ThumbailPath, job.DurationSeconds)
	if errors.Is(err, repository.ErrNotFound) {
		log.Printf("Warning: no catalog entry found for %s S%dE%d", job.UUID, job.Season, job.Episode)
	} else if err != nil {
		log.Printf("catalog update failed for %s S%dE%d: %v", job.UUID, job.Season, job.Episode, err)
	}
}

// extractX264Header scans the initial bytes of the file for the x264 encoder options string.
func extractX264Header(filePath string) string {
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer f.Close()

	buf := make([]byte, 65536) // 64KB is sufficient to capture the SEI user data NAL unit
	n, err := f.Read(buf)
	if err != nil || n == 0 {
		return ""
	}

	marker := []byte("x264 - core")
	idx := bytes.Index(buf[:n], marker)
	if idx == -1 {
		return ""
	}

	// Extract up to the null terminator
	end := bytes.IndexByte(buf[idx:n], 0)
	if end == -1 {
		return string(buf[idx:n])
	}
	return string(buf[idx : idx+end])
}

func parseIntOption(header, pattern string) int {
	re := regexp.MustCompile(pattern)
	matches := re.FindStringSubmatch(header)
	if len(matches) < 2 {
		return -1
	}
	val, err := strconv.Atoi(matches[1])
	if err != nil {
		return -1
	}
	return val
}
