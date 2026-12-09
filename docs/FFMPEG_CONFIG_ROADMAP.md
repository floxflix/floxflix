# Roadmap — UI-Configurable FFmpeg, `canCopy` & Adaptive Streaming (Phase 3)

**Goal:** Let administrators configure FFmpeg from the Admin UI — tuning `canCopy` strictness (Smart TV compatibility vs. fast remuxing), toggling Adaptive Bitrate Streaming (ABR) on or off, managing subtitles/multi-audio/HDR tonemapping, and adjusting transcoding & HLS packaging — persisted in the database with live effect on new conversion jobs and zero container restarts.  
**Status:** Phase 3A–3D implemented (DB + queue/policy + Settings API + Admin UI) · Phase 3E (ABR pipeline execution) pending.  
**Related:** [`RELATIONAL_DATABASE_DESIGN.md`](RELATIONAL_DATABASE_DESIGN.md) · [`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md) · [`PERMISSIONS_ROADMAP.md`](PERMISSIONS_ROADMAP.md)

---

## 1. Why This Exists

Previously, every decision in `internal/queue/queue.go` was either hardcoded or frozen in environment variables:

- **`isSafeToCopyVideo`** originally enforced a single ultra-strict Smart TV policy: H.264 + `yuv420p` + progressive + `Baseline/Main/High` ≤ level 4.2 + mandatory `x264 - core` SEI header + `vbv_maxrate`/`vbv_bufsize` + closed GOP + `keyint ≤ ceil(fps × hls_segment_time)`.
  - That is ideal for older Smart TVs (fix #37), **but** rejects files encoded by NVENC, VideoToolbox, QSV, HandBrake without VBV, or slightly longer GOPs — forcing expensive CPU re-encodes even when all household devices are modern browsers/phones/Apple TVs.
  - Conversely, operators with picky TVs may want to **force re-encoding** (`never` copy) or tighten audio/channel limits (e.g., downmix 5.1 AAC to stereo).
- **Video/audio encoding flags** (`libx264`, `-preset veryfast`, `-crf 23`, `-b:a 128k`, `-ac 2`) were hardcoded in `processJob`.
- **HLS packaging flags** (`HLS_SEGMENT_TIME`, `HLS_SEGMENT_TYPE`, `HLS_LIST_SIZE`) required editing `.env` and restarting the server.
- **Adaptive Streaming features** ([`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md) — ABR bitrate ladder, subtitle extraction, multi-audio tracks, HDR tonemapping, hardware acceleration, and source retention) have very different CPU/disk trade-offs depending on whether FloxFlix runs on a LAN-only mini-PC or a remote WAN server — making UI toggles essential so admins can enable or disable ABR and related pipeline features without redeploying.

Phase 3 moves these controls into a validated runtime configuration stored in `app_settings` (`internal/queue/policy.go`, `internal/models/ffmpeg_config.go`, `internal/handlers/settings.go`) and editable from the React Admin UI (`web/src/pages/admin/settings/`).

---

## 2. Storage Model (`app_settings` — Phase 3 Migration)

Reuse a single generic key-value table in `004_app_settings.sql` (see [`RELATIONAL_DATABASE_DESIGN.md`](RELATIONAL_DATABASE_DESIGN.md) §3 Phase 3):

- **PostgreSQL:** `app_settings (key TEXT PRIMARY KEY, value JSONB NOT NULL, updated_by UUID REFERENCES users(id) ON DELETE SET NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`
- **SQLite:** `app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL CHECK (json_valid(value)), updated_by TEXT REFERENCES users(id) ON DELETE SET NULL, updated_at TEXT NOT NULL)`

The FFmpeg configuration lives under `key = 'ffmpeg_config'`.

### Precedence / Fallback Order
1. **Database row** `app_settings['ffmpeg_config']` (when present — set via Admin UI)
2. **Environment variables** (`HLS_SEGMENT_TIME`, `HLS_SEGMENT_TYPE`, `HLS_LIST_SIZE`, plus the [`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md) §9 vars: `HLS_LADDER`, `HLS_PLAYLIST_TYPE`, `SUBTITLES_EXTRACT`, `SUBTITLES_SIDECAR`, `AUDIO_ALL_TRACKS`, `AUDIO_SURROUND_PASSTHROUGH`, `TONEMAP_HDR`, `FFMPEG_HWACCEL`, `KEEP_SOURCE`)
3. **Built-in defaults** (matches current FloxFlix behavior 1-to-1 — single-rendition with `adaptive_streaming.enabled = false` and `video_copy.mode = "strict"` — so upgrades have zero unintended behavior change)

Each conversion job snapshots the effective config when `processJob` starts, so saving new settings in the UI never mutates an in-flight FFmpeg run.

---

## 3. Configuration Schema (`ffmpeg_config`)

```json
{
  "video_copy": {
    "mode": "strict",
    "allowed_codecs": ["h264"],
    "allowed_pix_fmts": ["yuv420p"],
    "require_progressive": true,
    "allowed_profiles": ["Baseline", "Constrained Baseline", "Main", "High"],
    "max_level": 42,
    "require_x264_header": true,
    "require_vbv": true,
    "reject_open_gop": true,
    "enforce_keyint": true,
    "max_keyint_multiplier": 1.0
  },
  "audio_copy": {
    "mode": "copy_compatible",
    "allowed_codecs": ["aac"],
    "max_channels": 0
  },
  "video_encode": {
    "codec": "libx264",
    "hwaccel": "none",
    "preset": "veryfast",
    "crf": 23,
    "pix_fmt": "yuv420p",
    "profile": "",
    "level": "",
    "maxrate": "",
    "bufsize": "",
    "force_keyframes": true,
    "tonemap_hdr": true,
    "threads": 0
  },
  "audio_encode": {
    "codec": "aac",
    "bitrate": "128k",
    "channels": 2,
    "map_all_tracks": false,
    "surround_passthrough": false
  },
  "subtitles": {
    "extract_text": false,
    "pickup_sidecar": false,
    "image_subtitle_policy": "skip_warn"
  },
  "adaptive_streaming": {
    "enabled": false,
    "never_upscale": true,
    "allow_source_rung_copy": false,
    "rungs": [
      { "name": "1080p", "height": 1080, "video_bitrate": "5000k", "audio_bitrate": "128k" },
      { "name": "720p",  "height": 720,  "video_bitrate": "2800k", "audio_bitrate": "128k" },
      { "name": "480p",  "height": 480,  "video_bitrate": "1400k", "audio_bitrate": "96k"  }
    ]
  },
  "hls": {
    "segment_time": 10,
    "segment_type": "fmp4",
    "playlist_type": "vod",
    "list_size": 0,
    "independent_segments": true
  },
  "pipeline": {
    "keep_source": false
  }
}
```

### 3.1 `video_copy.mode` Presets

Presets let admins pick a restrictiveness level in one click while still supporting `"custom"` mode for individual toggles:

| Preset (`mode`) | Behavior | Best For |
| --- | --- | --- |
| **`strict`** *(default)* | Current FloxFlix checks: H.264, `yuv420p`, progressive, profile ≤ High, level ≤ 4.2, x264 SEI + VBV + closed GOP + `keyint ≤ 1.0×(fps×segTime)`. | Older Smart TVs (Tizen, WebOS, Roku) & maximum compatibility |
| **`balanced`** | H.264, `yuv420p`, progressive, profile ≤ High, level ≤ 4.2. **Skips** `x264` header / VBV checks (so HW-encoded H.264 can remux) and allows `keyint` up to `2.0×` when present. | Mixed households (modern TVs, browsers, phones) with HW-encoded sources |
| **`permissive`** | Copies any H.264 (or HEVC when `hls.segment_type = "fmp4"`) with `yuv420p` (or `yuv420p10le` for HEVC) and level ≤ 5.1; no x264/VBV/keyint checks. | Fast remuxing on low-CPU servers (NAS, Raspberry Pi) for modern clients |
| **`always`** | Copies whenever `info.VideoCodec` is in `allowed_codecs` (still applies `-bsf:v h264_mp4toannexb` for `mpegts`). | Pre-curated libraries where source files are already known-good |
| **`never`** | Always re-encodes using `video_encode` settings (guarantees exact keyframe cadence, VBV, profile, and level). | Troubleshooting playback glitches or standardizing every stream |
| **`custom`** | Evaluates each individual boolean/limit field directly as configured in the UI. | Power users fine-tuning specific checks |

### 3.2 `audio_copy.mode` Options
- **`copy_compatible`** *(default)*: copy when `info.AudioCodec` is in `allowed_codecs` (default `["aac"]`) and, if `max_channels > 0`, stream channel count ≤ `max_channels` (needs `channels` added to `ffprobeOutput` in `internal/queue/probe.go`).
- **`never`**: always re-encode audio to `audio_encode` (e.g., force stereo 128k AAC).

### 3.3 Adaptive Streaming (`adaptive_streaming`) & Interaction with `canCopy`

This directly controls [`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md) from the UI without requiring `.env` edits:

- **`adaptive_streaming.enabled = false`** *(default — equivalent to `HLS_LADDER=source`)*:
  - Produces a single HLS rendition (current pipeline).
  - `video_copy` policy (`strict` / `balanced` / `permissive` / `always` / `never` / `custom`) governs whether video is stream-copied or re-encoded.
- **`adaptive_streaming.enabled = true`**:
  - Produces a multi-rendition HLS package behind `master.m3u8` using the single-process `split` + `scale` filter graph and `-var_stream_map` ([`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md) §4.2).
  - **`never_upscale = true`** *(default)*: drops any rung whose `height` exceeds the probed source height (e.g., a 720p source only emits `720p` + `480p`).
  - **Interaction with `canCopy`:** ABR requires identical keyframe boundaries across every rung so switching quality does not stutter (§4.3). Therefore, when `adaptive_streaming.enabled = true`:
    - By default (`allow_source_rung_copy = false`), **all rungs are re-encoded** with aligned `-g`, `-keyint_min`, `-sc_threshold 0`, and `-force_key_frames`.
    - When `allow_source_rung_copy = true`, the highest rung matching the source resolution may still stream-copy **only if** `video_copy` passes strict GOP/keyframe alignment checks (forcing `enforce_keyint = true`, `reject_open_gop = true`, and `max_keyint_multiplier <= 1.0`). Lower rungs are always transcoded.
- **Independent Media Pipeline Toggles** (usable whether ABR is on or off):
  - `video_encode.tonemap_hdr`: apply `zscale` + `tonemap=hable` automatically when `color_transfer` is `smpte2084` / `arib-std-b67` (§0.4).
  - `video_encode.hwaccel`: `none` (software `libx264`) | `vaapi` | `nvenc` | `qsv` | `videotoolbox` with graceful fallback to software if the device is unavailable (§8).
  - `subtitles.extract_text` / `subtitles.pickup_sidecar` / `subtitles.image_subtitle_policy` (`skip_warn` | `ignore`): preserve text subtitles as WebVTT instead of discarding them (§5).
  - `audio_encode.map_all_tracks` / `audio_encode.surround_passthrough`: map every audio track into `#EXT-X-MEDIA:TYPE=AUDIO` and optionally keep EC-3 5.1 alongside stereo AAC (§6).
  - `pipeline.keep_source`: retain the uploaded original after conversion instead of deleting it (§8).

*(Note: fields tied to Adaptive Streaming phases not yet implemented in `internal/queue/` — such as ABR rung rendering, subtitle extraction, multi-audio mapping, or HW accel — can be persisted and surfaced with a clear "Requires ABR pipeline" / feature-flag capability badge in the UI until their corresponding `ADAPTIVE_STREAMING_ROADMAP.md` phases ship.)*

### 3.4 Security & Validation Rules (Non-Negotiable)
- **Never accept raw FFmpeg CLI strings from the UI.** Every setting maps to a strongly-typed Go field validated against an explicit allowlist before saving and before building `exec.Command("ffmpeg", args...)`:
  - `video_encode.codec`: `libx264` (and HW encoders `h264_nvenc`, `h264_vaapi`, `h264_qsv`, `h264_videotoolbox` only when matching `hwaccel`)
  - `video_encode.hwaccel`: `none`, `vaapi`, `nvenc`, `qsv`, `videotoolbox`
  - `video_encode.preset`: `ultrafast`, `superfast`, `veryfast`, `faster`, `fast`, `medium`, `slow`, `slower`, `veryslow`
  - `video_encode.crf`: integer in `[14, 35]`
  - `video_encode.pix_fmt`: `yuv420p`
  - `video_encode.profile`: `""`, `baseline`, `main`, `high`
  - `video_encode.level`: `""`, `3.1`, `4.0`, `4.1`, `4.2`, `5.0`, `5.1`
  - `video_encode.maxrate` / `bufsize`: `""` or regex `^[1-9][0-9]{0,4}[kKmM]$`
  - `video_encode.threads`: integer in `[0, 64]`
  - `audio_encode.codec`: `aac`
  - `audio_encode.bitrate`: `64k`, `96k`, `128k`, `160k`, `192k`, `256k`, `320k`
  - `audio_encode.channels`: `0` (preserve), `1`, `2`, `6`
  - `subtitles.image_subtitle_policy`: `skip_warn`, `ignore`
  - `adaptive_streaming.rungs`: 1–5 rungs when `enabled = true`; `height` allowlisted (`2160`, `1440`, `1080`, `720`, `480`, `360`), unique heights in descending order; `video_bitrate` regex `^[1-9][0-9]{2,4}[kKmM]$`; `audio_bitrate` from the audio bitrate allowlist.
  - `hls.segment_time`: integer in `[2, 30]`
  - `hls.segment_type`: `fmp4`, `mpegts`
  - `hls.playlist_type`: `vod`, `event` (default `vod`)
  - `hls.list_size`: integer in `[0, 1000]`
  - Cross-field validation:
    - Reject `hevc` in `video_copy.allowed_codecs` when `hls.segment_type == "mpegts"` (HEVC HLS requires `fmp4`).
    - Require `bufsize` whenever `maxrate` is set.
    - Require at least 1 valid rung when `adaptive_streaming.enabled == true`.

---

## 4. API Surface

Protected by admin / settings privilege (`settings:read` / `settings:manage`, falling back to admin role until [`PERMISSIONS_ROADMAP.md`](PERMISSIONS_ROADMAP.md) lands):

| Endpoint | Purpose |
| --- | --- |
| `GET /v1/api/settings/ffmpeg` | Returns effective `ffmpeg_config`, source (`"database"` vs `"default"`), `updated_at`, `updated_by`, preset definitions, and server capabilities (e.g., detected HW encoders & enabled ABR pipeline phases). |
| `PUT /v1/api/settings/ffmpeg` | Validates payload against Go allowlists, upserts `app_settings['ffmpeg_config']`, and returns the saved effective config. |
| `POST /v1/api/settings/ffmpeg/reset` | Deletes `app_settings['ffmpeg_config']` so the server falls back to env/built-in defaults. |
| `POST /v1/api/settings/ffmpeg/preview` | Dry-runs validation and returns the rendered FFmpeg argument templates (single-stream copy path, single-stream transcode path, or ABR ladder command when `adaptive_streaming.enabled = true`) and effective `canCopy` rules without saving. |

---

## 5. Admin UI Design (`web/src/pages/admin/settings/ffmpeg.tsx`)

Add a **Settings → Transcoding (FFmpeg)** page to the Admin sidebar:

1. **Stream-Copy (`canCopy`) Strictness Selector**
   - Radio cards for `Strict (Smart TVs)`, `Balanced`, `Permissive (Fast Remux)`, `Always Copy`, `Always Re-encode`, and `Custom`.
   - Selecting any preset updates the rule summary immediately; toggling any individual rule switches the mode to `Custom`.
   - Shows a contextual note when Adaptive Streaming is enabled explaining how `canCopy` interacts with keyframe-aligned ABR rungs.
2. **Collapsible Advanced `canCopy` Rules**
   - Allowed codecs, pixel formats, allowed H.264 profiles, max level (`3.1`–`5.1` / unlimited), progressive-only toggle, require x264 SEI header, require VBV, reject open GOP, enforce keyframe interval + multiplier, and audio copy policy + max channels.
3. **Adaptive Bitrate Streaming (ABR) Panel**
   - Master **Enable Adaptive Streaming (ABR)** toggle (`false` = single stream / low CPU, `true` = multi-rendition `master.m3u8` ladder).
   - Quick ladder presets (`1080p + 720p + 480p`, `720p + 480p`, `Custom`) with editable rungs (resolution, video bitrate, audio bitrate), `Never upscale` toggle, and `Allow stream-copy for top rung (strict GOP)` toggle.
   - Clear CPU & storage impact hint (~2.5× CPU, ~1.6× disk for 3 rungs).
4. **Video, Audio, Subtitles & Pipeline Panels**
   - Video: hardware acceleration selector (annotated with server-detected availability), preset dropdown, CRF slider, optional H.264 profile/level/VBV caps, HDR→SDR tonemapping toggle, thread limit.
   - Audio & Subtitles: bitrate, channels, map all audio tracks toggle, EC-3 surround passthrough toggle, extract embedded text subtitles to WebVTT, pick up sidecar `.srt` files, image-subtitle policy.
   - HLS & Retention: segment duration (`2–30s`), container type (`fmp4` vs `mpegts`), playlist type (`vod`), playlist list size, independent segments, and **Keep original source file** toggle.
5. **Live FFmpeg Command Preview & Actions**
   - Read-only preview of the generated FFmpeg command(s) (from `/preview`) + **Save** and **Reset to Defaults** buttons.

---

## 6. Implementation Status

1. **[x] Phase 3A — Persistence (`internal/database/` + `internal/repository/`):**
   - Added `004_app_settings.sql` for PostgreSQL and SQLite.
   - Added `models.AppSetting`, `models.FFmpegConfig` (including `AdaptiveStreamingConfig`, `SubtitlesConfig`, etc.), and `SettingsRepository` (`Get`, `Upsert`, `Delete`) with conformance tests in `repository_test.go`.
2. **[x] Phase 3B — FFmpeg Policy & Queue Wiring (`internal/queue/`):**
   - Extended `ffprobeOutput`/`mediaInfo` with audio `Channels`, video `Height`, and `ColorTransfer`.
   - Added `FFmpegConfig` preset resolution, allowlist validator, and `BuildFFmpegArgs(cfg, ...)` / `isSafeToCopyVideo(inputPath, info, cfg)` + `isSafeToCopyAudio(info, cfg)` (including `-hls_playlist_type vod` and `keep_source`).
   - Added table-driven unit tests (`internal/queue/policy_test.go`) covering every preset (`strict`, `balanced`, `permissive`, `always`, `never`, `custom`), ABR on/off behavior, and invalid config rejections.
   - Wired `SettingsRepository` into `ConversionQueue` so each job snapshots the latest effective config with env/default fallback.
3. **[x] Phase 3C — HTTP API (`internal/handlers/settings.go`):**
   - Implemented `GET`, `PUT`, `POST /reset`, and `POST /preview` endpoints with admin/settings authz and handler tests (`internal/handlers/settings_test.go`).
4. **[x] Phase 3D — Admin UI (`web/src/pages/admin/settings/`):**
   - Built the Transcoding (FFmpeg) Settings page (including preset selector, advanced `canCopy` rules, ABR toggle & ladder editor, and live command preview) and wired it into the Admin sidebar (`web` `v1.1.1`).
5. **[ ] Phase 3E — Adaptive Streaming Pipeline Execution ([`ADAPTIVE_STREAMING_ROADMAP.md`](ADAPTIVE_STREAMING_ROADMAP.md)):**
   - Wire the `adaptive_streaming.enabled = true` branch (`split`/`scale`/`-var_stream_map`/`master.m3u8`), HDR tonemapping filter, subtitle WebVTT extraction, multi-audio mapping, and HW accel into `processJob`, driven directly by `FFmpegConfig`.
