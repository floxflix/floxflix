-- 003_phase2_tables.sql (PostgreSQL — Phase 2 Roadmap Tables: Queue, Watch Progress, Dedupe)

CREATE TABLE IF NOT EXISTS conversion_jobs (
    id               UUID PRIMARY KEY,
    catalog_item_id  UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    season_number    INTEGER,
    episode_number   INTEGER,
    content_type     TEXT NOT NULL CHECK (content_type IN ('movie', 'tvshow')),
    input_path       TEXT NOT NULL,
    output_dir       TEXT NOT NULL,
    output_name      TEXT NOT NULL,
    thumbnail_path   TEXT,
    duration_seconds DOUBLE PRECISION,
    status           TEXT NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'processing', 'completed', 'failed', 'cancelled')),
    progress_percent DOUBLE PRECISION NOT NULL DEFAULT 0,
    attempts         INTEGER NOT NULL DEFAULT 0,
    max_attempts     INTEGER NOT NULL DEFAULT 3,
    last_error       TEXT,
    source           TEXT NOT NULL DEFAULT 'http',
    worker_id        TEXT,
    claimed_at       TIMESTAMPTZ,
    queued_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at     TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_conversion_jobs_pending ON conversion_jobs (queued_at ASC)
    WHERE status = 'pending';

CREATE INDEX IF NOT EXISTS idx_conversion_jobs_catalog ON conversion_jobs (catalog_item_id, season_number, episode_number);

CREATE TABLE IF NOT EXISTS watch_progress (
    viewer_id        UUID NOT NULL REFERENCES viewers(id) ON DELETE CASCADE,
    catalog_item_id  UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    season_number    INTEGER NOT NULL DEFAULT 0 CHECK (season_number >= 0),
    episode_number   INTEGER NOT NULL DEFAULT 0 CHECK (episode_number >= 0),
    position_seconds DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (position_seconds >= 0),
    duration_seconds DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    completed        BOOLEAN NOT NULL DEFAULT FALSE,
    completed_at     TIMESTAMPTZ,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (viewer_id, catalog_item_id, season_number, episode_number)
);

CREATE INDEX IF NOT EXISTS idx_watch_progress_continue ON watch_progress (viewer_id, updated_at DESC)
    WHERE completed = FALSE;

CREATE INDEX IF NOT EXISTS idx_watch_progress_updated_at ON watch_progress (updated_at);

CREATE TABLE IF NOT EXISTS ingested_files (
    file_unique_id  TEXT PRIMARY KEY,
    catalog_item_id UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    season_number   INTEGER,
    episode_number  INTEGER,
    ingested_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ingested_files_catalog ON ingested_files (catalog_item_id, season_number, episode_number);
