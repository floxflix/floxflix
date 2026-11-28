-- 001_initial.sql (PostgreSQL — Phase 1 Core Tables)

CREATE TABLE IF NOT EXISTS users (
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

CREATE UNIQUE INDEX IF NOT EXISTS uq_users_username_lower ON users (LOWER(username));
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_email_lower    ON users (LOWER(email));

CREATE TABLE IF NOT EXISTS viewers (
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

CREATE INDEX IF NOT EXISTS idx_viewers_user_id ON viewers (user_id);

CREATE TABLE IF NOT EXISTS token_blacklist (
    jti        TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_token_blacklist_expires_at ON token_blacklist (expires_at);

CREATE TABLE IF NOT EXISTS genres (
    id         UUID PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_genres_name_lower ON genres (LOWER(name));

CREATE TABLE IF NOT EXISTS cast_members (
    id          UUID PRIMARY KEY,
    name        TEXT NOT NULL,
    birth_date  TEXT,
    nationality TEXT,
    gender      TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cast_members_name_lower ON cast_members (LOWER(name));

CREATE TABLE IF NOT EXISTS catalog_items (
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
    file_path                  TEXT,
    duration_seconds           DOUBLE PRECISION,
    skip_intro_display_message TEXT,
    intro_start_time                     TEXT,
    intro_end_time                       TEXT,
    default_next_episode_offset_seconds  INTEGER CHECK (default_next_episode_offset_seconds >= 0),
    source                               TEXT NOT NULL DEFAULT 'http',
    source_ref                 TEXT,
    media_metadata             JSONB,
    created_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_catalog_items_type_created ON catalog_items (type, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_catalog_items_title_lower  ON catalog_items (LOWER(title));

CREATE TABLE IF NOT EXISTS episodes (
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

CREATE TABLE IF NOT EXISTS catalog_item_genres (
    catalog_item_id UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    genre_id        UUID NOT NULL REFERENCES genres(id) ON DELETE CASCADE,
    PRIMARY KEY (catalog_item_id, genre_id)
);

CREATE INDEX IF NOT EXISTS idx_catalog_item_genres_genre_id ON catalog_item_genres (genre_id);

CREATE TABLE IF NOT EXISTS catalog_item_cast (
    catalog_item_id UUID NOT NULL REFERENCES catalog_items(id) ON DELETE CASCADE,
    cast_member_id  UUID NOT NULL REFERENCES cast_members(id) ON DELETE CASCADE,
    PRIMARY KEY (catalog_item_id, cast_member_id)
);

CREATE INDEX IF NOT EXISTS idx_catalog_item_cast_member_id ON catalog_item_cast (cast_member_id);
