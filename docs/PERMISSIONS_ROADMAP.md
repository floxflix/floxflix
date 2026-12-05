# Roadmap — Scoped Permissions (`module:action`)

**Goal:** Enforce one privilege model across the Go API and React admin UI without adding extra DB tables or storing brittle UI paths.  
**Status:** Proposal / not implemented.  
**Related:** [`RELATIONAL_DATABASE_DESIGN.md`](RELATIONAL_DATABASE_DESIGN.md) · [`AUTH_AND_MEDIA_SECURITY_ROADMAP.md`](AUTH_AND_MEDIA_SECURITY_ROADMAP.md)

---

## 1. Storage Model

Keep `users.privileges` as a `JSONB` (PostgreSQL) / JSON `TEXT` (SQLite) array of `module:action` strings (no `user_permissions` table, no UI-paths column).

- Default for new users: `["catalog:read"]`
- Full admin wildcard: `["*"]` (also supports module wildcards like `"catalog:*"`)

| Module | Actions | Guards |
| --- | --- | --- |
| `catalog` | `read`, `write`, `update`, `delete` | Movies, TV shows, episodes, uploads |
| `genres` | `read`, `write`, `update`, `delete` | Genres CRUD |
| `cast` | `read`, `write`, `update`, `delete` | Cast members CRUD |
| `users` | `read`, `write`, `update`, `delete`, `manage` | Users CRUD, role/privilege edits |
| `queue` | `read`, `manage` | Conversion queue info & cleanup |

---

## 2. Steps

1. **Backend allowlist & middleware** (`internal/middleware/authz.go`):
   - Validate `privileges` against the canonical allowlist on user create/update.
   - Add `RequirePrivilege("module:action")` matching exact scope, `module:*`, or `*` (returns `403`).
   - Attach middleware to all routes in `internal/handlers/`.
2. **Migration & seeds**:
   - Map legacy flat values (`read`, `write`, `update`, `delete`, `manage`) to scoped equivalents (or `*` for existing admins).
   - Update `002_seed_defaults.sql` admin seed to `["*"]`.
3. **Frontend gating** (`web/src/constants.tsx`):
   - Add `requiredPrivilege` to each route/menu item (e.g., `/dashboard/users/add` → `users:write`).
   - Filter sidebar items, routes, and action buttons using a shared `hasPrivilege(user.privileges, scope)` helper — paths stay in React, never in the DB.
4. **Admin UI** (`web/src/pages/admin/users/create.tsx`):
   - Replace the flat privileges multi-select with grouped `module:action` checkboxes plus quick role presets (`Viewer`, `Editor`, `Admin`).
