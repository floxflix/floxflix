# Relational Database Design (PostgreSQL & SQLite)

**Status:** Phase 1, Phase 2 & Phase 3 (`app_settings`) schema/repositories implemented (`internal/database/` + `internal/repository/`)  
**Related:** [`EMBEDDED_DATABASE_ROADMAP.md`](EMBEDDED_DATABASE_ROADMAP.md) · [`WATCH_PROGRESS_ROADMAP.md`](WATCH_PROGRESS_ROADMAP.md) · [`TELEGRAM_INGEST_ROADMAP.md`](TELEGRAM_INGEST_ROADMAP.md) · [`AUTH_AND_MEDIA_SECURITY_ROADMAP.md`](AUTH_AND_MEDIA_SECURITY_ROADMAP.md) · [`PERMISSIONS_ROADMAP.md`](PERMISSIONS_ROADMAP.md) · [`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md) · [`FFMPEG_CONFIG_ROADMAP.md`](FFMPEG_CONFIG_ROADMAP.md)

This document defines FloxFlix's relational schema targeting **PostgreSQL** (`jackc/pgx/v5`) for production / multi-replica deployments, with 1-to-1 structural parity for **SQLite** (`modernc.org/sqlite`) in embedded / standalone mode.

---

## 1. Entity-Relationship Diagram

![FloxFlix Relational Database ERD](assets/relational_db_erd.svg)

<details>
<summary>Mermaid ER diagram source (editable / native GitHub render)</summary>

```mermaid
erDiagram
    users ||--o{ viewers : "owns"
    catalog_items ||--o{ episodes : "has (tvshow)"
    catalog_items ||--o{ catalog_item_genres : "tagged with"
    genres ||--o{ catalog_item_genres : "categorizes"
    catalog_items ||--o{ catalog_item_cast : "features"
    cast_members ||--o{ catalog_item_cast : "appears in"
    catalog_items ||--o{ conversion_jobs : "transcoded by"
    catalog_items ||--o{ ingested_files : "deduped by"
    viewers ||--o{ watch_progress : "tracks"
    catalog_items ||--o{ watch_progress : "watched in"
    users ||--o{ app_settings : "updates (nullable)"

    users {
        uuid id PK
        text username UK
        text email UK
        text password_hash
        text avatar
        text role
        jsonb privileges
        jsonb profile
        int token_version
        timestamptz created_at
        timestamptz updated_at
    }

    viewers {
        uuid id PK
        uuid user_id FK
        text name
        text color
        text pin_hash
        boolean use_pin
        text status
        text max_maturity_rating
        text preferred_audio_lang
        text preferred_subtitle_lang
        timestamptz created_at
        timestamptz updated_at
    }

    token_blacklist {
        text jti PK
        timestamptz created_at
        timestamptz expires_at
    }

    catalog_items {
        uuid id PK
        text title
        text type
        int release_year
        double rating
        text maturity_rating
        text description
        text bg_image
        text status
        text file_path
        double duration_seconds
        text skip_intro_display_message
        text intro_start_time
        text intro_end_time
        int default_next_episode_offset_seconds
        text source
        text source_ref
        jsonb media_metadata
        timestamptz created_at
        timestamptz updated_at
    }

    episodes {
        uuid id PK
        uuid catalog_item_id FK
        int season_number
        int episode_number
        text title
        double duration_seconds
        text file_path
        text thumbnail_path
        text status
        text skip_intro_display_message
        text intro_start_time
        text intro_end_time
        text next_episode_time
        jsonb media_metadata
        timestamptz created_at
        timestamptz updated_at
    }

    genres {
        uuid id PK
        text name UK
        timestamptz created_at
        timestamptz updated_at
    }

    cast_members {
        uuid id PK
        text name
        date birth_date
        text nationality
        text gender
        timestamptz created_at
        timestamptz updated_at
    }

    catalog_item_genres {
        uuid catalog_item_id PK,FK
        uuid genre_id PK,FK
    }

    catalog_item_cast {
        uuid catalog_item_id PK,FK
        uuid cast_member_id PK,FK
    }

    conversion_jobs {
        uuid id PK
        uuid catalog_item_id FK
        int season_number
        int episode_number
        text content_type
        text input_path
        text output_dir
        text output_name
        text thumbnail_path
        double duration_seconds
        text status
        double progress_percent
        int attempts
        int max_attempts
        text last_error
        text source
        text worker_id
        timestamptz claimed_at
        timestamptz queued_at
        timestamptz completed_at
    }

    watch_progress {
        uuid viewer_id PK,FK
        uuid catalog_item_id PK,FK
        int season_number PK
        int episode_number PK
        double position_seconds
        double duration_seconds
        boolean completed
        timestamptz completed_at
        timestamptz updated_at
    }

    ingested_files {
        text file_unique_id PK
        uuid catalog_item_id FK
        int season_number
        int episode_number
        timestamptz ingested_at
    }

    app_settings {
        text key PK
        jsonb value
        uuid updated_by FK
        timestamptz updated_at
    }
```

</details>

---

## 2. Core Design Decisions

### 2.1 Unified Primary Key: App-Generated UUIDv7
Today every Go model carries **two** identifiers: `ID bson.ObjectID` (`_id`) and `UUID string` (`uuid`). Handlers are split — `users`, `genres`, `cast`, and JWT `claims.UserID` query by `_id`, while `viewers` and `catalog` query by `uuid`.

- **Decision:** Use a single `id UUID PRIMARY KEY` generated in Go via **UUIDv7** (time-sortable for B-tree locality in both PostgreSQL and SQLite).
- **API transition:** Response structs can emit both `"id"` and `"uuid"` with the same UUID string until the frontend and `floxflix-telegram-bot` drop the duplicate field, removing `bson.ObjectID` immediately.

### 2.2 Normalize `episodes` Into a Dedicated Table
In MongoDB, `seasons[].episodes[]` was nested inside `catalog`, forcing `arrayFilters` updates in `internal/handlers/videos.go` and `internal/queue/queue.go`, manual Go-side duplicate checking, and `sortSeasons()`.

Making `episodes` a first-class table with `UNIQUE (catalog_item_id, season_number, episode_number)`:
- Enforces `(show, season, episode)` uniqueness atomically at the DB level.
- Replaces nested document rewrites with single-row `UPDATE episodes SET ...`.
- Makes `GET /v1/api/videos/{id}/season/{season}` a direct indexed `ORDER BY episode_number ASC` lookup.
- Gives every episode its own `updated_at` ([`WATCH_PROGRESS_ROADMAP.md`](WATCH_PROGRESS_ROADMAP.md) §0.2) and simplifies "next episode" queries for Continue Watching.
- Skips an unnecessary `seasons` table for now (since `Season` has no attributes beyond `season_number`); grouping rows by `season_number` in Go preserves the existing JSON shape.

### 2.3 Relational Where Queried, `JSONB` Where Document-Shaped
- `users.profile` — optional nested address/name struct, never filtered in SQL.
- `users.privileges` — small, bounded list of privilege scopes (supporting `module:action`, `module:*`, wildcard `"*"`, and legacy flat values `["read", "write", "update", "delete", "manage"]`; default `["read"]`), enforced at runtime by `middleware.RequirePrivilege` and managed in the Admin UI. Keeping it as `JSONB` (PostgreSQL) / JSON `TEXT` (SQLite) rather than a separate `user_permissions` table avoids extra joins on login/refresh across both drivers while directly matching the `[]string` JWT claim. Introduce dedicated `permissions` / `user_permissions` (or RBAC) tables only if FloxFlix later needs per-resource/per-library scoping, custom user-defined roles, or per-grant metadata (`granted_by`, `granted_at`, `expires_at`).
- `catalog_items.media_metadata` & `episodes.media_metadata` — variable-shape `ffprobe` streams, ABR `renditions[]`, `audio_tracks[]`, and `subtitles[]` ([`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md) §7).
- `app_settings.value` — runtime admin-configurable JSON payloads (starting with `key = 'ffmpeg_config'` for `canCopy` strictness, encoding parameters, and HLS packaging in [`FFMPEG_CONFIG_ROADMAP.md`](FFMPEG_CONFIG_ROADMAP.md)). Using a keyed `app_settings` table avoids schema migrations every time a new UI setting is added, while Go structs and allowlists enforce strict typing and validation before persistence.

### 2.4 Schema Cleanups vs. MongoDB
- **`cast_members` (not `cast`):** `CAST` is a SQL reserved keyword in PostgreSQL and SQLite.
- **`thumbnail_path` (not `thumbail_path`):** Fixes the DB column typo while Go struct tags keep JSON compatibility.
- **Show-level next-episode default (`default_next_episode_offset_seconds`):** Replaces the unused `next_episode_time` string on `catalog_items` with a nullable integer offset (seconds before episode end, e.g., `90` for anime / `35` for sitcoms). Resolution order for playback: (1) per-episode `episodes.next_episode_time`, (2) `episode.duration_seconds - catalog_items.default_next_episode_offset_seconds`, (3) global `VITE_DEFAULT_NEXT_EPISODE_OFFSET` (`15s`).
- **Real unique index on `genres`:** Fixes the bug in `internal/database/mongo.go` where an unused `categories` collection was indexed instead of `genres`.
- **`ON DELETE CASCADE` everywhere:** Deleting a user or catalog item automatically cleans up viewers, episodes, jobs, dedupe records, and watch progress — eliminating dangling references.

---

## 3. PostgreSQL DDL

### Phase 1 — Core Tables (Current Application Surface)

```sql
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- 1. Users
CREATE TABLE users (
    id            UUID PRIMARY KEY,
    username      TEXT NOT NULL,
    email         TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    avatar        TEXT,
    role          TEXT NOT NULL DEFAULT 'user',
    privileges    JSONB NOT NULL DEFAULT '["read"]'::jsonb,
    profile       JSONB,
    token_version INTEGER NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX uq_users_username_lower ON users (LOWER(username));
CREATE UNIQUE INDEX uq_users_email_lower    ON users (LOWER(email));

-- 2. Viewers
CREATE TABLE viewers (
    id                      UUID PRIMARY KEY,
    user_id                 UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name                    TEXT NOT NULL,
    color                   TEXT NOT NULL DEFAULT '#1890ff',
    pin_hash                TEXT,
    use_pin                 BOOLEAN NOT NULL DEFAULT FALSE,
    status                  TEXT NOT NULL DEFAULT 'active',
    max_maturity_rating     TEXT,
    preferred_audio_lang    TEXT,
    preferred_subtitle_lang TEXT,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_viewers_user_id ON viewers (user_id);

-- 3. Token Blacklist
CREATE TABLE token_blacklist (
    jti        TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_token_blacklist_expires_at ON token_blacklist (expires_at);

-- 4. Genres
CREATE TABLE genres (
    id         UUID PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX uq_genres_name_lower ON genres (LOWER(name));

-- 5. Cast Members
CREATE TABLE cast_members (
    id          UUID PRIMARY KEY,
    name        TEXT NOT NULL,
    birth_date  DATE,
    nationality TEXT,
    gender      TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_cast_members_name_lower ON cast_members (LOWER(name));

-- 6. Catalog Items (Movies & TV Show headers)
CREATE TABLE catalog_items (
    id                         UUID PRIMARY KEY,
    title                      TEXT NOT NULL,
    type                       TEXT NOT NULL CHECK (type IN ('movie', 'tvshow')),
    release_year               INTEGER,
    rating                     DOUBLE PRECISION,
    maturity_rating            TEXT,
    description                TEXT,
    bg_image                   TEXT,
    status                     TEXT NOT NULL DEFAULT 'In-Progress'
                               CHECK (status IN ('In-Progress', 'Ready', 'Failed')),

    -- Playback & TV show defaults
    file_path                           TEXT,
    duration_seconds                    DOUBLE PRECISION,
    skip_intro_display_message          TEXT,
    intro_start_time                    TEXT,
    intro_end_time                      TEXT,
    default_next_episode_offset_seconds INTEGER CHECK (default_next_episode_offset_seconds >= 0),

    -- Ingest provenance & adaptive streaming metadata
    source                     TEXT NOT NULL DEFAULT 'http',
    source_ref                 TEXT,
    media_metadata             JSONB,

    created_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_catalog_items_type_created ON catalog_items (type, created_at DESC);
CREATE INDEX idx_catalog_items_title_trgm   ON catalog_items USING GIN (title gin_trgm_ops);

-- 7. Episodes (TV Show children)
CREATE TABLE episodes (
    id                         UUID PRIMARY KEY,
    catalog_item_id            UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    season_number              INTEGER NOT NULL CHECK (season_number > 0),
    episode_number             INTEGER NOT NULL CHECK (episode_number > 0),
    title                      TEXT,
    duration_seconds           DOUBLE PRECISION,
    file_path                  TEXT,
    thumbnail_path             TEXT,
    status                     TEXT NOT NULL DEFAULT 'In-Progress'
                               CHECK (status IN ('In-Progress', 'Ready', 'Failed')),
    skip_intro_display_message TEXT,
    intro_start_time           TEXT,
    intro_end_time             TEXT,
    next_episode_time          TEXT,
    media_metadata             JSONB,
    created_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT uq_episodes_show_season_ep
        UNIQUE (catalog_item_id, season_number, episode_number)
);

-- 8. Many-to-Many Join Tables
CREATE TABLE catalog_item_genres (
    catalog_item_id UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    genre_id        UUID NOT NULL REFERENCES genres(id) ON DELETE CASCADE,
    PRIMARY KEY (catalog_item_id, genre_id)
);

CREATE INDEX idx_catalog_item_genres_genre_id ON catalog_item_genres (genre_id);

CREATE TABLE catalog_item_cast (
    catalog_item_id UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    cast_member_id  UUID NOT NULL REFERENCES cast_members(id) ON DELETE CASCADE,
    PRIMARY KEY (catalog_item_id, cast_member_id)
);

CREATE INDEX idx_catalog_item_cast_member_id ON catalog_item_cast (cast_member_id);
```

### Phase 2 — Roadmap Tables (Queue, Watch Progress, Dedupe)

```sql
-- 9. Persistent Conversion Queue (TELEGRAM_INGEST_ROADMAP §6)
CREATE TABLE conversion_jobs (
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

CREATE INDEX idx_conversion_jobs_pending ON conversion_jobs (queued_at ASC)
    WHERE status = 'pending';

CREATE INDEX idx_conversion_jobs_catalog ON conversion_jobs (catalog_item_id, season_number, episode_number);

-- 10. Watch Progress (WATCH_PROGRESS_ROADMAP §3)
CREATE TABLE watch_progress (
    viewer_id        UUID NOT NULL REFERENCES viewers(id) ON DELETE CASCADE,
    catalog_item_id  UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    season_number    INTEGER NOT NULL DEFAULT 0,
    episode_number   INTEGER NOT NULL DEFAULT 0,
    position_seconds DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (position_seconds >= 0),
    duration_seconds DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    completed        BOOLEAN NOT NULL DEFAULT FALSE,
    completed_at     TIMESTAMPTZ,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (viewer_id, catalog_item_id, season_number, episode_number)
);

CREATE INDEX idx_watch_progress_continue ON watch_progress (viewer_id, updated_at DESC)
    WHERE completed = FALSE;

CREATE INDEX idx_watch_progress_updated_at ON watch_progress (updated_at);

-- 11. Telegram Ingest Deduplication (TELEGRAM_INGEST_ROADMAP §3.6 & §6)
CREATE TABLE ingested_files (
    file_unique_id  TEXT PRIMARY KEY,
    catalog_item_id UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    season_number   INTEGER,
    episode_number  INTEGER,
    ingested_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

### Phase 3 — Runtime Application Settings (UI-Configurable FFmpeg & `canCopy`)

```sql
-- 12. Key-Value Application Settings (FFMPEG_CONFIG_ROADMAP §2)
-- Holds structured runtime settings edited from the Admin UI, starting with
-- key = 'ffmpeg_config' (video/audio canCopy policy, transcode params, HLS).
CREATE TABLE app_settings (
    key         TEXT PRIMARY KEY,
    value       JSONB NOT NULL,
    updated_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

*(SQLite parity: `value TEXT NOT NULL CHECK (json_valid(value))`, `updated_by TEXT REFERENCES users(id) ON DELETE SET NULL`, `updated_at TEXT NOT NULL`.)*

---

## 4. Key Query Patterns

### Atomic Job Claim (`FOR UPDATE SKIP LOCKED`)
```sql
WITH next_job AS (
    SELECT id
    FROM conversion_jobs
    WHERE status = 'pending'
    ORDER BY queued_at ASC
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
UPDATE conversion_jobs j
SET status     = 'processing',
    worker_id  = $1,
    claimed_at = NOW(),
    attempts   = attempts + 1
FROM next_job
WHERE j.id = next_job.id
RETURNING j.*;
```

### Watch Progress Upsert
```sql
INSERT INTO watch_progress (
    viewer_id, catalog_item_id, season_number, episode_number,
    position_seconds, duration_seconds, completed, completed_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
ON CONFLICT (viewer_id, catalog_item_id, season_number, episode_number)
DO UPDATE SET
    position_seconds = EXCLUDED.position_seconds,
    duration_seconds = EXCLUDED.duration_seconds,
    completed        = EXCLUDED.completed,
    completed_at     = COALESCE(watch_progress.completed_at, EXCLUDED.completed_at),
    updated_at       = NOW();
```

### Continue Watching (Collapsed to One Card per Show)
```sql
WITH latest_per_item AS (
    SELECT DISTINCT ON (catalog_item_id)
        catalog_item_id, season_number, episode_number,
        position_seconds, duration_seconds, updated_at
    FROM watch_progress
    WHERE viewer_id = $1
      AND completed = FALSE
    ORDER BY catalog_item_id, updated_at DESC
)
SELECT l.*, c.title, c.type, c.bg_image
FROM latest_per_item l
JOIN catalog_items c ON c.id = l.catalog_item_id
WHERE c.status = 'Ready'
ORDER BY l.updated_at DESC
LIMIT $2;
```

### Periodic Expiration Cleanup (Replaces Mongo TTL Indexes)
```sql
DELETE FROM token_blacklist WHERE expires_at < NOW();
DELETE FROM watch_progress  WHERE updated_at < NOW() - INTERVAL '365 days';
```

### Runtime Settings Upsert (Phase 3)
```sql
INSERT INTO app_settings (key, value, updated_by, updated_at)
VALUES ($1, $2::jsonb, $3, NOW())
ON CONFLICT (key)
DO UPDATE SET
    value      = EXCLUDED.value,
    updated_by = EXCLUDED.updated_by,
    updated_at = EXCLUDED.updated_at;
```

---

## 5. PostgreSQL ↔ SQLite Parity Matrix

| Concept | PostgreSQL (`jackc/pgx/v5`) | SQLite (`modernc.org/sqlite`) |
| --- | --- | --- |
| Primary keys | `UUID` | `TEXT` (36-char UUIDv7) |
| Timestamps | `TIMESTAMPTZ` | `TEXT` (UTC RFC3339Nano) |
| JSON columns | `JSONB` | `TEXT` + `CHECK (json_valid(col))` |
| Booleans | `BOOLEAN` | `INTEGER` (`0` / `1`) |
| Foreign keys | Enforced by default | `PRAGMA foreign_keys = ON;` on open |
| Concurrency | MVCC | `PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000;` |
| Case-insensitive unique | `UNIQUE (LOWER(col))` | `UNIQUE (col COLLATE NOCASE)` |
| Title search | `title ILIKE '%' \|\| $1 \|\| '%'` + `pg_trgm` | `title LIKE '%' \|\| ? \|\| '%'` |
| Job claiming | `FOR UPDATE SKIP LOCKED` | `BEGIN IMMEDIATE` tx + `UPDATE ... RETURNING *` |
| Continue Watching dedupe | `DISTINCT ON (catalog_item_id)` | `ROW_NUMBER() OVER (PARTITION BY catalog_item_id ORDER BY updated_at DESC)` |

---

## 6. Decisions Locked In (Phase 1)

1. **ID unification:** All entities use a single app-generated UUIDv7 primary key (`id`), emitted under both `"id"` and `"uuid"` JSON keys for backwards compatibility with the web UI and `floxflix-telegram-bot`.
2. **`cast_members` normalization:** `birth_date`, `nationality`, and `gender` are nullable in SQL so catalog ingestion auto-upserts cast names into `cast_members` and links them via `catalog_item_cast`.
3. **Engine target:** Shipped **PostgreSQL (`jackc/pgx/v5`) + embedded SQLite (`modernc.org/sqlite`)** behind `internal/database/` and `internal/repository/`, and removed MongoDB (`mongo-driver`) completely.
4. **Query layer:** Hand-written SQL split cleanly per entity in `internal/repository/` (`user`, `viewer`, `token`, `genre`, `cast`, `catalog`) with a shared conformance test suite (`repository_test.go`).
5. **Show-level next-episode default:** Stored as `catalog_items.default_next_episode_offset_seconds` (nullable `INTEGER >= 0`) rather than a separate table, preserving `episodes.next_episode_time` for per-episode overrides.
6. **User privileges as JSON (`users.privileges`):** Stored as a `JSONB` / JSON `TEXT` array of privilege scopes (`module:action`, `module:*`, `"*"`, plus legacy flat values `read`, `write`, `update`, `delete`, `manage`; default `["read"]`) rather than a `user_permissions` join table, keeping auth lookups single-row across PostgreSQL and SQLite. Revisit normalization only if per-resource permissions, custom roles, or grant metadata (`granted_by`, `expires_at`) are introduced.
