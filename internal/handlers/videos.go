package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/floxflix/floxflix/internal/config"
	"github.com/floxflix/floxflix/internal/middleware"
	"github.com/floxflix/floxflix/internal/models"
	"github.com/floxflix/floxflix/internal/queue"
	"github.com/floxflix/floxflix/internal/repository"
	"github.com/floxflix/floxflix/internal/storage"
	"github.com/floxflix/floxflix/internal/utils"
	"github.com/go-chi/chi/v5"
)

var allowedExtensions = map[string]bool{
	".mp4": true, ".avi": true, ".flv": true, ".mkv": true,
	".mov": true, ".wmv": true, ".webm": true,
}

type episodeMetadata struct {
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Title   string `json:"title"`
}

func parseEpisodeMetadata(r *http.Request) episodeMetadata {
	var metadata episodeMetadata
	if metaStr := r.FormValue("metadata"); metaStr != "" {
		json.Unmarshal([]byte(metaStr), &metadata)
	}
	if metadata.Season == 0 {
		metadata.Season = 1
	}
	if metadata.Episode == 0 {
		metadata.Episode = 1
	}
	return metadata
}

func videoExtAllowed(filename string) bool {
	return allowedExtensions[strings.ToLower(filepath.Ext(filename))]
}

func saveUploadedFile(path string, src io.Reader) error {
	dst, err := os.Create(path)
	if err != nil {
		return err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return err
	}
	return dst.Close()
}

// resolveSourceFile confines an upload-root-relative path taken from a request
// body to the upload folder and returns the path the queue should read. The
// queue feeds it to ffmpeg and deletes it once the conversion succeeds, and the
// bot route is unauthenticated, so a path that escapes the root must never
// reach a job.
func resolveSourceFile(uploadFolder, relPath string) (string, error) {
	if !videoExtAllowed(relPath) {
		return "", fmt.Errorf("file type %s not allowed", filepath.Ext(relPath))
	}

	clean := filepath.Clean(relPath)
	if clean == "." || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid source path")
	}

	root, err := os.OpenRoot(uploadFolder)
	if err != nil {
		return "", fmt.Errorf("upload folder unavailable")
	}
	defer root.Close()

	// root.Open refuses traversal and symlinks that leave the upload folder.
	f, err := root.Open(clean)
	if err != nil {
		return "", fmt.Errorf("source file not found: %s", relPath)
	}
	defer f.Close()

	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("source file not found: %s", relPath)
	}

	return storage.Resolve(uploadFolder, clean), nil
}

// conversionJobs turns the source files a created catalog item points at into
// queue jobs: file_path on the item for a movie, on each episode for a show.
// An item that names no source file simply produces no jobs.
func conversionJobs(cfg *config.Config, item models.CatalogItem) ([]queue.Job, error) {
	if item.Type == "movie" {
		if item.FilePath == "" {
			return nil, nil
		}

		inputPath, err := resolveSourceFile(cfg.UploadFolder, item.FilePath)
		if err != nil {
			return nil, err
		}

		layout := storage.MovieLayout(item.Title)
		return []queue.Job{{
			UUID:        item.UUID,
			InputPath:   inputPath,
			OutputDir:   layout.Dir,
			OutputName:  layout.OutputName,
			ContentType: item.Type,
		}}, nil
	}

	var jobs []queue.Job
	for _, season := range item.Seasons {
		for _, episode := range season.Episodes {
			if episode.FilePath == "" {
				continue
			}

			inputPath, err := resolveSourceFile(cfg.UploadFolder, episode.FilePath)
			if err != nil {
				return nil, err
			}

			layout := storage.EpisodeLayout(item.Title, season.SeasonNumber, episode.EpisodeNumber)
			jobs = append(jobs, queue.Job{
				UUID:        item.UUID,
				InputPath:   inputPath,
				OutputDir:   layout.Dir,
				OutputName:  layout.OutputName,
				ContentType: item.Type,
				Season:      season.SeasonNumber,
				Episode:     episode.EpisodeNumber,
			})
		}
	}
	return jobs, nil
}

func RegisterVideoRoutes(r chi.Router, catalog repository.CatalogRepository, tokens repository.TokenRepository, cfg *config.Config, q *queue.ConversionQueue) {
	// Bot routes
	r.Post("/v1/api/bot/videos", handleCreateVideo(catalog, cfg, q))
	r.Post("/v1/api/bot/videos/{id}/new-episode", handleCreateEpisode(catalog, cfg, q))
	r.Get("/v1/api/bot/titles", handleListVideosByTitle(catalog))

	// Protected routes
	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(cfg.JWTSecret, tokens))
		r.With(middleware.RequirePrivilege("read", "catalog:read", "catalog:*")).Get("/v1/api/videos/{vtype}/list", handleListVideosByType(catalog))
		r.With(middleware.RequirePrivilege("read", "catalog:read", "catalog:*")).Get("/v1/api/videos/{id}/details", handleGetVideoDetails(catalog))
		r.With(middleware.RequirePrivilege("read", "catalog:read", "catalog:*")).Get("/v1/api/videos/{id}/season/{season}", handleGetVideoBySeason(catalog))
		r.With(middleware.RequirePrivilege("read", "catalog:read", "catalog:*")).Get("/v1/api/videos/image/*", handleBgImage(cfg))
		r.With(middleware.RequirePrivilege("read", "catalog:read", "catalog:*")).Get("/v1/api/videos/stream/*", handleStream(cfg))
		r.With(middleware.RequirePrivilege("read", "catalog:read", "catalog:*")).Get("/v1/api/videos", handleListVideos(catalog))
		r.With(middleware.RequirePrivilege("read", "catalog:read", "catalog:*")).Get("/v1/api/videos/queue/info", handleQueueInfo(q))
		r.With(middleware.RequirePrivilege("write", "catalog:write", "catalog:*")).Post("/v1/api/videos", handleCreateVideo(catalog, cfg, q))
		r.With(middleware.RequirePrivilege("write", "catalog:write", "catalog:*")).Post("/v1/api/videos/upload", handleUploadVideo(catalog, cfg, q))
		r.With(middleware.RequirePrivilege("write", "catalog:write", "catalog:*")).Post("/v1/api/videos/{id}/new-episode", handleCreateEpisode(catalog, cfg, q))
		r.With(middleware.RequirePrivilege("write", "catalog:write", "catalog:*")).Post("/v1/api/videos/queue/start", handleQueueStart(q))
		r.With(middleware.RequirePrivilege("write", "catalog:write", "catalog:*")).Post("/v1/api/videos/queue/cleanup", handleQueueCleanup(q))
		r.With(middleware.RequirePrivilege("update", "catalog:update", "catalog:*")).Put("/v1/api/videos/{id}/new-episode", handleAddEpisode(catalog, cfg, q))
		r.With(middleware.RequirePrivilege("update", "catalog:update", "catalog:*")).Put("/v1/api/videos/{uuid}/season/{season}/episode/{episode}", handleUpdateVideoBySeasonAndEpisode(catalog))

	})
}

func handleListVideos(catalog repository.CatalogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		items, err := catalog.List(ctx)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch videos")
			return
		}

		utils.Success(w, http.StatusOK, items)
	}
}

func handleListVideosByTitle(catalog repository.CatalogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		title := r.URL.Query().Get("title")
		if title == "" {
			utils.Error(w, http.StatusNotFound, "Title not found")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		items, err := catalog.SearchByTitle(ctx, title)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch videos")
			return
		}

		if len(items) == 0 {
			utils.Error(w, http.StatusNotFound, "Title not found")
			return
		}

		utils.Success(w, http.StatusOK, items)
	}
}

func handleListVideosByType(catalog repository.CatalogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vtype := chi.URLParam(r, "vtype")
		if vtype != "movie" && vtype != "tvshow" {
			utils.Error(w, http.StatusBadRequest, "Type must be 'movie' or 'tvshow'")
			return
		}

		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		if perPage < 1 || perPage > 100 {
			perPage = 20
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		offset := (page - 1) * perPage
		items, total, err := catalog.ListByType(ctx, vtype, perPage, offset)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch videos")
			return
		}

		totalPages := (total + int64(perPage) - 1) / int64(perPage)

		utils.Success(w, http.StatusOK, map[string]any{
			"status": "success",
			"data":   items,
			"pagination": models.Pagination{
				Page:       page,
				PerPage:    perPage,
				Total:      total,
				TotalPages: totalPages,
			},
		})
	}
}

func handleGetVideoDetails(catalog repository.CatalogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contentID := chi.URLParam(r, "id")

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		item, err := catalog.GetByID(ctx, contentID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Content not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch content")
			return
		}

		utils.Success(w, http.StatusOK, item)
	}
}

func handleGetVideoBySeason(catalog repository.CatalogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contentID := chi.URLParam(r, "id")
		seasonNum, err := strconv.Atoi(chi.URLParam(r, "season"))
		if err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid season number")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		episodes, err := catalog.GetSeasonEpisodes(ctx, contentID, seasonNum)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Season not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to fetch season")
			return
		}

		utils.Success(w, http.StatusOK, episodes)
	}
}

func handleUpdateVideoBySeasonAndEpisode(catalog repository.CatalogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contentUUID := chi.URLParam(r, "uuid")
		seasonNumber, err := strconv.Atoi(chi.URLParam(r, "season"))
		if err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid season")
			return
		}

		episodeNumber, err := strconv.Atoi(chi.URLParam(r, "episode"))
		if err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid episode")
			return
		}

		var updates models.Episode
		if err := utils.DecodeBody(r, &updates); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		var patch repository.EpisodePatch
		if updates.Title != "" {
			v := updates.Title
			patch.Title = &v
		}
		if updates.SkipIntroDisplayMessage != "" {
			v := updates.SkipIntroDisplayMessage
			patch.SkipIntroDisplayMessage = &v
		}
		if updates.IntroStartTime != "" {
			v := updates.IntroStartTime
			patch.IntroStartTime = &v
		}
		if updates.IntroEndTime != "" {
			v := updates.IntroEndTime
			patch.IntroEndTime = &v
		}
		if updates.NextEpisodeTime != "" {
			v := updates.NextEpisodeTime
			patch.NextEpisodeTime = &v
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := catalog.UpdateEpisodeMetadata(ctx, contentUUID, seasonNumber, episodeNumber, patch); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, fmt.Sprintf("Content %s season %v episode %v not found", contentUUID, seasonNumber, episodeNumber))
				return
			}
			utils.Error(w, http.StatusInternalServerError, err.Error())
			return
		}

		utils.JSON(w, http.StatusOK, map[string]string{
			"message": "Episode updated successfully",
		})
	}
}

func handleStream(cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		root, err := os.OpenRoot(cfg.UploadFolder)
		if err != nil {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("Invalid file path %v", err))
			return
		}
		defer root.Close()

		relPath := filepath.Clean(chi.URLParam(r, "*"))
		if relPath == "." || filepath.IsAbs(relPath) {
			utils.Error(w, http.StatusBadRequest, "Invalid file path")
			return
		}

		ext := strings.ToLower(filepath.Ext(relPath))

		switch ext {
		case ".m3u8":
			w.Header().Set("Content-Type", "application/x-mpegURL")
		case ".ts":
			w.Header().Set("Content-Type", "video/MP2T")
		case ".m4s":
			w.Header().Set("Content-Type", "video/iso.segment")
		case ".mp4":
			w.Header().Set("Content-Type", "video/mp4")
		}

		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, root.FS(), relPath)
	}
}

func handleBgImage(cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		root, err := os.OpenRoot(cfg.UploadFolder)
		if err != nil {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("Invalid file path %s", cfg.UploadFolder))
			return
		}
		defer root.Close()

		relPath := filepath.Clean(chi.URLParam(r, "*"))
		if relPath == "." || filepath.IsAbs(relPath) {
			fmt.Printf("relPath: %s", relPath)
			utils.Error(w, http.StatusBadRequest, "Invalid file path")
			return
		}

		ext := strings.ToLower(filepath.Ext(relPath))
		switch ext {
		case ".jpg":
			w.Header().Set("Content-Type", "image/jpeg")
		case ".png":
			w.Header().Set("Content-Type", "image/png")
		case ".jpeg":
			w.Header().Set("Content-Type", "image/jpeg")
		}

		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, root.FS(), relPath)
	}
}

func handleCreateVideo(catalog repository.CatalogRepository, cfg *config.Config, q *queue.ConversionQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var item models.CatalogItem
		if err := utils.DecodeBody(r, &item); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if item.Title == "" || item.Type == "" {
			utils.Error(w, http.StatusBadRequest, "Title and type are required")
			return
		}
		if item.DefaultNextEpisodeOffsetSeconds != nil && *item.DefaultNextEpisodeOffsetSeconds < 0 {
			utils.Error(w, http.StatusBadRequest, "default_next_episode_offset_seconds must be non-negative")
			return
		}

		now := time.Now().UTC()
		id := repository.NewID()
		item.ID = id
		item.UUID = id
		item.Status = "In-Progress"
		item.CreatedAt = now
		item.UpdatedAt = now

		// Resolve the source files before inserting, so a bad path fails the
		// request instead of leaving a catalog entry stuck In-Progress.
		jobs, err := conversionJobs(cfg, item)
		if err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := catalog.Create(ctx, &item); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to create content")
			return
		}

		// The processor runs from startup, so queued jobs are picked up on the
		// next tick.
		for _, job := range jobs {
			q.Add(job)
		}

		utils.Success(w, http.StatusCreated, map[string]any{
			"status": "success",
			"id":     item.UUID,
			"queued": len(jobs),
		})
	}
}

// episodeRequest is the JSON body of handleCreateEpisode: an episode as the
// catalog stores it, plus the season it belongs to. file_path is an
// upload-root-relative source file, like the one handleCreateVideo takes.
type episodeRequest struct {
	models.Episode
	Season int `json:"season"`
}

// handleCreateEpisode is handleCreateVideo for a single episode of an existing
// show: the file is already in the upload folder, the body names it, and the
// episode is pushed onto the show before its conversion job is queued.
func handleCreateEpisode(catalog repository.CatalogRepository, cfg *config.Config, q *queue.ConversionQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contentUUID := chi.URLParam(r, "id")

		var req episodeRequest
		if err := utils.DecodeBody(r, &req); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Season == 0 {
			req.Season = 1
		}
		if req.EpisodeNumber == 0 {
			req.EpisodeNumber = 1
		}
		if req.Season < 0 || req.EpisodeNumber < 0 {
			utils.Error(w, http.StatusBadRequest, "Season and episode number must be positive")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		item, err := catalog.GetByID(ctx, contentUUID)
		if err != nil {
			utils.Error(w, http.StatusNotFound, "Content not found")
			return
		}

		if item.Type != "tvshow" {
			utils.Error(w, http.StatusBadRequest, "Content is not a TV show")
			return
		}

		// Resolve the source file before inserting, so a bad path fails the
		// request instead of leaving an episode stuck In-Progress.
		var jobs []queue.Job
		if req.FilePath != "" {
			inputPath, err := resolveSourceFile(cfg.UploadFolder, req.FilePath)
			if err != nil {
				utils.Error(w, http.StatusBadRequest, err.Error())
				return
			}

			layout := storage.EpisodeLayout(item.Title, req.Season, req.EpisodeNumber)
			jobs = append(jobs, queue.Job{
				UUID:        item.UUID,
				InputPath:   inputPath,
				OutputDir:   layout.Dir,
				OutputName:  layout.OutputName,
				ContentType: item.Type,
				Season:      req.Season,
				Episode:     req.EpisodeNumber,
			})
		}

		newEpisode := req.Episode
		newEpisode.Status = "In-Progress"

		if err := catalog.AddEpisode(ctx, contentUUID, req.Season, newEpisode); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, fmt.Sprintf("Season %d episode %d already exists", req.Season, req.EpisodeNumber))
				return
			}
			if errors.Is(err, repository.ErrNotFound) {
				utils.Error(w, http.StatusNotFound, "Content not found")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to add episode")
			return
		}

		for _, job := range jobs {
			q.Add(job)
		}

		utils.Success(w, http.StatusCreated, map[string]any{
			"status":  "success",
			"uuid":    contentUUID,
			"season":  req.Season,
			"episode": req.EpisodeNumber,
			"queued":  len(jobs),
		})
	}
}

func handleUploadVideo(catalog repository.CatalogRepository, cfg *config.Config, q *queue.ConversionQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(cfg.MaxFileSize); err != nil {
			utils.Error(w, http.StatusBadRequest, "File too large or invalid form data")
			return
		}

		file, header, err := r.FormFile("file")
		if err != nil {
			utils.Error(w, http.StatusBadRequest, "File is required")
			return
		}
		defer file.Close()

		const maxUploadSize = 2 * 1024 * 1024 // 2MB poster limit
		hasImage := true
		image, poster, err := r.FormFile("bg_image")
		if err != nil {
			if errors.Is(err, http.ErrMissingFile) {
				hasImage = false
			} else {
				utils.Error(w, http.StatusBadRequest, "Invalid bg_image upload")
				return
			}
		}

		if hasImage {
			defer image.Close()
			if poster.Size > maxUploadSize {
				utils.Error(w, http.StatusBadRequest, "Poster file size exceeds the 2MB limit")
				return
			}

			buff := make([]byte, 512)
			if _, err := image.Read(buff); err != nil {
				http.Error(w, "Failed to read file headers", http.StatusInternalServerError)
				return
			}

			if _, err := image.Seek(0, io.SeekStart); err != nil {
				http.Error(w, "Failed to reset file pointer", http.StatusInternalServerError)
				return
			}

			fileType := http.DetectContentType(buff)
			if fileType != "image/jpeg" && fileType != "image/png" && fileType != "image/jpg" {
				http.Error(w, "Unsupported file format. Please upload JPEG, PNG, or JPG.", http.StatusBadRequest)
				return
			}
		}

		if !videoExtAllowed(header.Filename) {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("File type %s not allowed", filepath.Ext(header.Filename)))
			return
		}

		contentType := r.FormValue("type")
		if contentType != "movie" && contentType != "tvshow" {
			utils.Error(w, http.StatusBadRequest, "Type must be 'movie' or 'tvshow'")
			return
		}

		var values map[string]any
		if err := json.Unmarshal([]byte(r.FormValue("values")), &values); err != nil {
			utils.Error(w, http.StatusBadRequest, "Invalid values JSON")
			return
		}

		title, _ := values["title"].(string)
		if title == "" {
			utils.Error(w, http.StatusBadRequest, "Title is required in values")
			return
		}

		contentUUID := repository.NewID()
		now := time.Now().UTC()

		var showDetails struct {
			Title                   string `json:"title"`
			SkipIntroDisplayMessage string `json:"skip_intro_display_message"`
			IntroStartTime          string `json:"intro_start_time"`
			IntroEndTime            string `json:"intro_end_time,omitempty"`
			NextEpisodeTime         string `json:"next_episode_time,omitempty"`
		}

		var layout storage.Layout
		var season, episode int
		if contentType == "movie" {
			layout = storage.MovieLayout(title)
		} else {
			metadata := parseEpisodeMetadata(r)
			season, episode = metadata.Season, metadata.Episode
			layout = storage.EpisodeLayout(title, season, episode)
		}

		item := models.CatalogItem{
			ID:        contentUUID,
			UUID:      contentUUID,
			Title:     title,
			Type:      contentType,
			Status:    "In-Progress",
			CreatedAt: now,
			UpdatedAt: now,
		}

		if hasImage {
			item.BGImage = filepath.Join(layout.TitleDir, filepath.Base(poster.Filename))
		}

		if ry, ok := values["release_year"].(float64); ok {
			item.ReleaseYear = int(ry)
		}
		if rating, ok := values["rating"].(float64); ok {
			item.Rating = rating
		}
		if desc, ok := values["description"].(string); ok {
			item.Description = desc
		}
		if offset, ok := values["default_next_episode_offset_seconds"].(float64); ok && offset >= 0 {
			v := int(offset)
			item.DefaultNextEpisodeOffsetSeconds = &v
		}
		if genres, ok := values["genre"].([]any); ok {
			for _, g := range genres {
				if s, ok := g.(string); ok {
					item.Genre = append(item.Genre, s)
				}
			}
		}
		if cast, ok := values["cast"].([]any); ok {
			for _, c := range cast {
				if s, ok := c.(string); ok {
					item.Cast = append(item.Cast, s)
				}
			}
		}

		if details, ok := values["show_details"].([]any); ok && len(details) > 0 {
			if m, ok := details[0].(map[string]any); ok {
				b, err := json.Marshal(m)
				if err != nil {
					utils.Error(w, http.StatusInternalServerError, "Error getting show details")
					return
				}

				if err := json.Unmarshal(b, &showDetails); err != nil {
					utils.Error(w, http.StatusInternalServerError, "Error unmarshal show details")
					return
				}
			}
		}

		if contentType != "movie" {
			item.Seasons = []models.Season{{
				SeasonNumber: season,
				Episodes: []models.Episode{{
					EpisodeNumber:           episode,
					Title:                   showDetails.Title,
					Status:                  "In-Progress",
					SkipIntroDisplayMessage: showDetails.SkipIntroDisplayMessage,
					IntroStartTime:          showDetails.IntroStartTime,
					IntroEndTime:            showDetails.IntroEndTime,
					NextEpisodeTime:         showDetails.NextEpisodeTime,
				}},
			}}
		}

		fullPath := storage.Resolve(cfg.UploadFolder, layout.Dir)

		if err := os.MkdirAll(fullPath, 0755); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to create upload directory")
			return
		}

		if hasImage {
			posterDir := storage.Resolve(cfg.UploadFolder, layout.TitleDir)
			if err := os.MkdirAll(posterDir, 0755); err != nil {
				utils.Error(w, http.StatusInternalServerError, "Failed to create upload directory")
				return
			}

			if err := saveUploadedFile(filepath.Join(posterDir, filepath.Base(poster.Filename)), image); err != nil {
				utils.Error(w, http.StatusInternalServerError, "Unable to save image locally")
				return
			}
		}

		inputPath := filepath.Join(fullPath, header.Filename)
		if err := saveUploadedFile(inputPath, file); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to save file")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		if err := catalog.Create(ctx, &item); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to create catalog entry")
			return
		}

		q.Add(queue.Job{
			UUID:        contentUUID,
			InputPath:   inputPath,
			OutputDir:   layout.Dir,
			OutputName:  layout.OutputName,
			ContentType: contentType,
			Season:      season,
			Episode:     episode,
		})

		utils.Success(w, http.StatusCreated, map[string]any{
			"status": "success",
			"id":     contentUUID,
		})
	}
}

func handleAddEpisode(catalog repository.CatalogRepository, cfg *config.Config, q *queue.ConversionQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contentUUID := chi.URLParam(r, "id")

		if err := r.ParseMultipartForm(cfg.MaxFileSize); err != nil {
			utils.Error(w, http.StatusBadRequest, "File too large or invalid form data")
			return
		}

		file, header, err := r.FormFile("file")
		if err != nil {
			utils.Error(w, http.StatusBadRequest, "File is required")
			return
		}
		defer file.Close()

		if !videoExtAllowed(header.Filename) {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("File type %s not allowed", filepath.Ext(header.Filename)))
			return
		}

		metadata := parseEpisodeMetadata(r)

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		item, err := catalog.GetByID(ctx, contentUUID)
		if err != nil {
			utils.Error(w, http.StatusNotFound, "Content not found")
			return
		}

		if item.Type != "tvshow" {
			utils.Error(w, http.StatusBadRequest, "Content is not a TV show")
			return
		}

		layout := storage.EpisodeLayout(item.Title, metadata.Season, metadata.Episode)
		fullPath := storage.Resolve(cfg.UploadFolder, layout.Dir)

		if err := os.MkdirAll(fullPath, 0755); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to create directory")
			return
		}

		inputPath := filepath.Join(fullPath, header.Filename)
		if err := saveUploadedFile(inputPath, file); err != nil {
			utils.Error(w, http.StatusInternalServerError, "Failed to save file")
			return
		}

		newEpisode := models.Episode{
			EpisodeNumber: metadata.Episode,
			Title:         metadata.Title,
			Status:        "In-Progress",
		}

		if err := catalog.AddEpisode(ctx, contentUUID, metadata.Season, newEpisode); err != nil {
			if errors.Is(err, repository.ErrConflict) {
				utils.Error(w, http.StatusConflict, fmt.Sprintf("Season %d episode %d already exists", metadata.Season, metadata.Episode))
				return
			}
			utils.Error(w, http.StatusInternalServerError, "Failed to add episode")
			return
		}

		q.Add(queue.Job{
			UUID:        contentUUID,
			InputPath:   inputPath,
			OutputDir:   layout.Dir,
			OutputName:  layout.OutputName,
			ContentType: "tvshow",
			Season:      metadata.Season,
			Episode:     metadata.Episode,
		})

		utils.Success(w, http.StatusOK, map[string]any{
			"status":  "success",
			"message": "Episode queued for processing",
		})
	}
}

func handleQueueInfo(q *queue.ConversionQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info := q.Info()
		// Sanitize: strip absolute paths and truncate error messages to prevent
		// leaking host filesystem layout or raw ffmpeg output to authenticated users.
		if jobs, ok := info["jobs"].([]queue.Job); ok {
			sanitized := make([]queue.Job, len(jobs))
			for i, job := range jobs {
				job.InputPath = filepath.Base(job.InputPath)
				job.OutputDir = filepath.Base(job.OutputDir)
				if len(job.Error) > 200 {
					job.Error = job.Error[:200] + "...(truncated)"
				}
				sanitized[i] = job
			}
			info["jobs"] = sanitized
		}
		utils.Success(w, http.StatusOK, info)
	}
}

func handleQueueStart(q *queue.ConversionQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q.Start()
		utils.Success(w, http.StatusOK, map[string]any{
			"status":  "success",
			"message": "Queue processor started",
		})
	}
}

func handleQueueCleanup(q *queue.ConversionQueue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		removed := q.Cleanup()
		utils.Success(w, http.StatusOK, map[string]any{
			"status":  "success",
			"removed": removed,
		})
	}
}
