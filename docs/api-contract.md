# SiteInspect API & Architecture Contract

This document defines the agreed contract between Backend, Frontend, Testing, and Verification agents. All existing server-rendered HTML routes (`GET /`, `GET /defects`, `POST /defects`) and security guarantees remain intact.

## 1. Data Model & JSON Schema

### `Defect` (`internal/model/defect.go`)
```json
{
  "id": 1,
  "title": "Cracked concrete slab",
  "location": "Level 02, east wing",
  "description": "Hairline crack ~40cm near column B4",
  "priority": "High",
  "status": "Open",
  "created_at": "2026-12-19 20:00:00",
  "updated_at": "2026-12-19 20:00:00"
}
```
Go struct fields and tags:
- `ID int` (`json:"id"`)
- `Title string` (`json:"title"`) — required, trimmed, 1–160 runes, valid UTF-8, no control characters
- `Location string` (`json:"location"`) — required, trimmed, 1–160 runes, valid UTF-8, no control characters
- `Description string` (`json:"description"`) — optional, trimmed, 0–1000 runes, valid UTF-8; normalize `\r\n` to `\n`, then reject any control characters except `\n` and `\t` (bare `\r` is rejected as `422`)
- `Priority string` (`json:"priority"`) — enum: `"Low"`, `"Medium"`, `"High"`
- `Status string` (`json:"status"`) — enum: `"Open"`, `"In progress"`, `"Resolved"` (new defects always start as `"Open"`)
- `CreatedAt string` (`json:"created_at"`) — SQLite timestamp (`CURRENT_TIMESTAMP`)
- `UpdatedAt string` (`json:"updated_at"`) — SQLite timestamp (defaults to `created_at`, updated on `PATCH`)

### `Summary` (`internal/model/defect.go`)
```json
{
  "total": 12,
  "open": 5,
  "in_progress": 4,
  "resolved": 3
}
```
Go struct fields and tags:
- `Total int` (`json:"total"`)
- `Open int` (`json:"open"`)
- `InProgress int` (`json:"in_progress"`)
- `Resolved int` (`json:"resolved"`)

### `DefectFilter` & `DefectUpdate` (`internal/model/defect.go`)
- `DefectFilter`: `Status string`, `Priority string`, `Query string`
- `DefectUpdate`: `Title *string`, `Location *string`, `Description *string`, `Priority *string`, `Status *string`

## 2. Database Schema & Migration

- Initial schema in `database/schema.sql` stays backwards-compatible.
- `repository.Open` applies idempotent versioned migrations using `PRAGMA user_version`:
  - Version `1`: Ensure `description TEXT NOT NULL DEFAULT ''` and `updated_at TEXT NOT NULL DEFAULT ''` columns exist on `defects` (backfilling `updated_at = created_at` where empty), plus indexes on `status` and `priority`.
  - Existing SQLite databases created before this change must upgrade cleanly without losing data.

## 3. Security & Middleware Contract (`internal/middleware/security.go`)

- **Existing HTML routes** (`/`, `/defects`): Unchanged. Unsafe requests require `Content-Type: application/x-www-form-urlencoded`, 8 KiB max body, and `csrf_token` form field matching the signed CSRF cookie.
- **API routes** (`/api/...`):
  - Subject to the exact same Host check, Basic Auth (when `APP_PASSWORD` is set), Origin check, `Sec-Fetch-Site` check, 8 KiB body limit, and write rate limiter (1/s, burst 20).
  - Unsafe requests (`POST`, `PATCH`, `PUT`, `DELETE`) require `X-CSRF-Token` header matching the signed CSRF cookie (`hmac.Equal`).
  - `POST`, `PATCH`, `PUT` require `Content-Type: application/json` (parsed with `mime.ParseMediaType`) and wrap `r.Body` with `http.MaxBytesReader(w, r.Body, 8*1024)` (without calling `ParseForm`). `handler/api.go` maps `*http.MaxBytesError` to `413 payload_too_large` JSON.
  - `DELETE` does not require a `Content-Type` header or body.
  - Middleware errors and `RequestLog` panic recoveries on `/api/...` paths return JSON (`Content-Type: application/json; charset=utf-8`) using the standard error envelope below.
- **CSP header**:
  `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'`
- **CSRF token exposure to JS**:
  Both `templates/index.html` and `templates/defects.html` render `<meta name="csrf-token" content="{{.CSRF}}">` in `<head>` (requiring `Home` handler to also pass `CSRF: middleware.Token(r)`).
- **Static assets**:
  Explicit route `GET /static/js/app.js` in `cmd/server/main.go` (no directory listing).

## 4. REST API Endpoints (`internal/handler/api.go`)

All responses set `Content-Type: application/json; charset=utf-8`.

### Error Envelope
```json
{
  "error": {
    "code": "validation_error",
    "message": "Human-readable description"
  }
}
```
Codes: `bad_request` (400), `unauthorized` (401), `forbidden` (403), `not_found` (404), `payload_too_large` (413), `unsupported_media_type` (415), `validation_error` (422), `rate_limited` (429), `internal_error` (500).

### `GET /api/defects`
- Query parameters (all optional):
  - `status`: `Open`, `In progress`, or `Resolved`
  - `priority`: `Low`, `Medium`, or `High`
  - `q`: case-insensitive substring search across `title`, `location`, and `description`. Trimmed first; whitespace-only `q` becomes `""` (`200 OK`, unfiltered). `q` > 160 runes, invalid UTF-8, or containing control characters returns `400 bad_request`. Repository escapes `\`, `%`, and `_` with `\` using `ESCAPE '\'` in SQLite `LIKE` clauses.
- Returns latest 200 matching defects ordered by `id DESC`, plus overall `summary`.
- `200 OK`: `{"defects": [...], "summary": {...}}` (never `null` for `defects`, always `[]`)
- `400 Bad Request`: invalid `status`, `priority`, or `q`

### `POST /api/defects`
- Request body: `{"title": "...", "location": "...", "priority": "Low|Medium|High", "description": "..."}` (decoded into a dedicated create struct with `DisallowUnknownFields()`, so `"status"` or any unknown field returns `400`; trailing JSON also rejected with `400`).
- `201 Created`: `{"defect": {...}, "summary": {...}}` with `Location: /api/defects/{id}` header.
- `400 Bad Request`: malformed JSON, empty body, or unknown fields.
- `413 Payload Too Large`: request body exceeds 8 KiB.
- `422 Unprocessable Entity`: validation failure.

### `GET /api/defects/{id}`
- `{id}` must be a positive integer (`>= 1`).
- `200 OK`: `{"defect": {...}}`
- `400 Bad Request`: non-numeric or `<= 0` ID.
- `404 Not Found`: defect does not exist.

### `PATCH /api/defects/{id}`
- Request body: any non-empty subset of `title`, `location`, `description`, `priority`, `status` (unknown JSON fields and trailing JSON rejected). `{}` or all-null fields (e.g. `{"title": null}` alone) are treated as an empty update (`400 bad_request`).
- `200 OK`: `{"defect": {...}, "summary": {...}}`
- `400 Bad Request`: invalid ID, malformed JSON, unknown fields, or empty update.
- `404 Not Found`: defect does not exist.
- `413 Payload Too Large`: request body exceeds 8 KiB.
- `422 Unprocessable Entity`: validation failure on any supplied field.

### `DELETE /api/defects/{id}`
- `204 No Content` (empty body).
- `400 Bad Request`: invalid ID.
- `404 Not Found`: defect does not exist.

### `GET /api/summary`
- `200 OK`: `{"summary": {"total": 0, "open": 0, "in_progress": 0, "resolved": 0}}`

## 5. Service & Repository Go Interface Contract

- `repository.ErrNotFound`: sentinel error when a defect ID does not exist.
- `repository.DefectRepository`:
  - `List(ctx context.Context) ([]model.Defect, error)`
  - `ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error)`
  - `GetByID(ctx context.Context, id int) (model.Defect, error)`
  - `Summary(ctx context.Context) (model.Summary, error)`
  - `Create(ctx context.Context, d model.Defect) (int64, error)`
  - `Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error)`
  - `Delete(ctx context.Context, id int) error`
- `*service.DefectService` methods:
  - `List(ctx context.Context) ([]model.Defect, error)`
  - `ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error)`
  - `GetByID(ctx context.Context, id int) (model.Defect, error)` (returns `ErrNotFound` for `id <= 0`)
  - `Summary(ctx context.Context) (model.Summary, error)`
  - `Create(ctx context.Context, d model.Defect) (int64, error)`
  - `Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error)` (returns `ErrNotFound` for `id <= 0`)
  - `Delete(ctx context.Context, id int) error` (returns `ErrNotFound` for `id <= 0`)
- `service` sentinel errors:
  - `ErrValidation`
  - `ErrNotFound` (equals/wraps `repository.ErrNotFound`)
  - `ErrInvalidFilter`
  - `ErrEmptyUpdate`
- `handler.NewAPI(defects *service.DefectService) *API` with `RegisterRoutes(mux *http.ServeMux)`.
