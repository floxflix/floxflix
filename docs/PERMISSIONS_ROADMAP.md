# Roadmap — Scoped Permissions (`module:action`)

**Goal:** Enforce one privilege model across the Go API and React admin UI without adding extra DB tables or storing brittle UI paths.  
**Status:** Implemented (backend route enforcement + Admin UI scoped permissions) · follow-up cleanup pending (server-side privilege allowlist validation and `user:*`/`users:*` & `queue:*` alignment).  
**Related:** [`RELATIONAL_DATABASE_DESIGN.md`](RELATIONAL_DATABASE_DESIGN.md) · [`AUTH_AND_MEDIA_SECURITY_ROADMAP.md`](AUTH_AND_MEDIA_SECURITY_ROADMAP.md)

---

## 1. Storage Model

Keep `users.privileges` as a `JSONB` (PostgreSQL) / JSON `TEXT` (SQLite) array of `module:action` strings (no `user_permissions` table, no UI-paths column).

- Default for new users: `["catalog:read"]`
- Full admin wildcard: `["*"]` (also supports module wildcards like `"catalog:*"`)

| Module | Actions | Guards |
| --- | --- | --- |
| `catalog` | `read`, `write`, `update`, `delete` | Movies, TV shows, episodes, streams, images, uploads, queue |
| `viewer` | `read`, `write`, `update`, `delete` | Viewer profiles CRUD (scoped to caller) |
| `genres` | `read`, `write`, `update`, `delete` | Genres CRUD |
| `cast` | `read`, `write`, `update`, `delete` | Cast members CRUD |
| `user` / `users` | `read`, `write`, `update`, `delete`, `manage` | Users CRUD, role/privilege edits *(API routes currently check `user:*`; UI defines `users:*`)* |
| `queue` | `read`, `manage` | Conversion queue info & cleanup *(UI module; API currently reuses `catalog:read` / `catalog:write`)* |
| `settings` | `read`, `manage` | FFmpeg transcoding & runtime settings (`/v1/api/settings/ffmpeg`) |

---

## 2. Implementation Status

1. **[x] Backend privilege middleware (`internal/middleware/jwt.go` & `internal/handlers/`):**
   - Implemented `middleware.RequirePrivilege` and `middleware.HasAnyPrivilege` (returns `403 Forbidden`), supporting `role: "admin"`, `"*"`, legacy `"manage"`, `module:*`, `module:action`, and legacy flat privileges (`read`, `write`, `update`, `delete`) for backwards compatibility.
   - Attached privilege checks to all protected routes across `videos.go`, `users.go`, `viewers.go`, `genres.go`, `cast.go`, and `settings.go` (including catalog reads, HLS streaming, and image serving).
2. **[x] Frontend gating (`web/src/utils/privileges.ts`, `web/src/constants.tsx`):**
   - Added `requiredPrivilege` to admin routes and sidebar items and gated navigation, routes, and actions via `hasPrivilege` / `hasAnyPrivilege` / `canAccessDashboard` (`web` `v1.1.1`).
3. **[x] Admin UI (`web/src/pages/admin/users/`):**
   - Replaced flat privileges multi-select with grouped `module:action` checkboxes and role presets (`Member`, `Editor`, `Admin`), with legacy flat-value normalization.
4. **[ ] Follow-up hardening:**
   - Validate `privileges` against a canonical Go allowlist on user create/update.
   - Align `user:*` (backend `users.go`) with `users:*` (UI `privileges.ts`) and split `/v1/api/videos/queue/*` to dedicated `queue:read` / `queue:manage` scopes.
   - Update `002_seed_defaults.sql` admin seed from flat privileges to `["*"]` (optional; `role: "admin"` and `"manage"` already grant full access).
