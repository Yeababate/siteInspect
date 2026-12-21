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


---

## 6. V2 Construction Field Features Contract

All V1 endpoints, fields, HTML forms, and security guarantees remain 100% backwards-compatible.

### 6.1 Extended `Defect` Fields (`internal/model/defect.go`)
Add optional construction-field metadata to `Defect` and `DefectUpdate`:
- `Category string` (`json:"category"`) — enum: `"General"`, `"Structural"`, `"Electrical"`, `"Plumbing"`, `"HVAC"`, `"Finishing"`, `"Safety"`. Defaults to `"General"` if omitted or empty on create.
- `Assignee string` (`json:"assignee"`) — optional, trimmed, 0–100 runes, valid UTF-8, no control characters.
- `DueDate string` (`json:"due_date"`) — optional, `""` or exact `YYYY-MM-DD` valid calendar date (`time.Parse("2006-01-02", v)`).
- `PhotoCount int` (`json:"photo_count"`) — read-only count of attached photos (populated on list/get).
- `Overdue bool` (`json:"overdue"`) — computed read-only flag: `true` when `due_date != ""` and `due_date < UTC today (YYYY-MM-DD)` and `status != "Resolved"`.

Extend `Summary`:
- `HighOpen int` (`json:"high_open"`) — count of defects with `priority = 'High'` and `status != 'Resolved'`.
- `Overdue int` (`json:"overdue"`) — count of defects with `due_date != ''` and `due_date < date('now')` and `status != 'Resolved'`.

Extend `DefectFilter`:
- `Category string` (`category` query param — must be empty or valid category enum, else `400 bad_request`).
- `Overdue bool` (`overdue` query param — `""`, `"true"`, `"false"`, `"1"`, `"0"`; any other value returns `400 bad_request`).

### 6.2 Photo & Activity Note Models (`internal/model/defect.go`)
- `Photo`:
  - `ID int` (`json:"id"`)
  - `DefectID int` (`json:"defect_id"`)
  - `Filename string` (`json:"filename"`) — original sanitized basename (for display, 1–160 runes)
  - `ContentType string` (`json:"content_type"`) — `"image/jpeg"`, `"image/png"`, or `"image/webp"`
  - `SizeBytes int64` (`json:"size_bytes"`)
  - `CreatedAt string` (`json:"created_at"`)
  - `URL string` (`json:"url"`) — `/api/defects/{defect_id}/photos/{id}`
  - (Internal storage key `StorageName string` with `json:"-"` — never exposed in JSON)
- `Note`:
  - `ID int` (`json:"id"`)
  - `DefectID int` (`json:"defect_id"`)
  - `Kind string` (`json:"kind"`) — `"comment"` or `"status_change"`
  - `Author string` (`json:"author"`) — optional trimmed 0–80 runes (defaults to `"Inspector"`)
  - `Body string` (`json:"body"`) — required trimmed 1–1000 runes (same newline rules as `description`)
  - `CreatedAt string` (`json:"created_at"`)

### 6.3 Database Migration v1 -> v2
`PRAGMA user_version` v1 -> v2 (idempotent):
- Add columns to `defects` if missing:
  - `category TEXT NOT NULL DEFAULT 'General'`
  - `assignee TEXT NOT NULL DEFAULT ''`
  - `due_date TEXT NOT NULL DEFAULT ''`
- Add index `idx_defects_category` on `defects(category)` and `idx_defects_due_date` on `defects(due_date)`.
- Create table `defect_photos`:
  ```sql
  CREATE TABLE IF NOT EXISTS defect_photos (
      id INTEGER PRIMARY KEY,
      defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
      storage_name TEXT NOT NULL UNIQUE,
      original_name TEXT NOT NULL,
      content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
      size_bytes INTEGER NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 5242880),
      created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
  );
  CREATE INDEX IF NOT EXISTS idx_defect_photos_defect_id ON defect_photos(defect_id);
  ```
- Create table `defect_notes`:
  ```sql
  CREATE TABLE IF NOT EXISTS defect_notes (
      id INTEGER PRIMARY KEY,
      defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
      kind TEXT NOT NULL DEFAULT 'comment' CHECK (kind IN ('comment', 'status_change')),
      author TEXT NOT NULL DEFAULT 'Inspector',
      body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 1000),
      created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
  );
  CREATE INDEX IF NOT EXISTS idx_defect_notes_defect_id ON defect_notes(defect_id);
  ```

### 6.4 Security Middleware Updates for Photo Uploads
- Standard `/api/...` JSON routes keep the 8 KiB body limit and `application/json` requirement.
- Photo upload route (`POST /api/defects/{id}/photos` — matched when method is `POST` and path starts with `/api/defects/` and ends with `/photos`):
  - Still requires exact Host, Basic Auth (if enabled), Origin, `Sec-Fetch-Site`, write rate limiter, and `X-CSRF-Token` header matching the signed CSRF cookie.
  - Requires `Content-Type: multipart/form-data`.
  - Wraps `r.Body` with `http.MaxBytesReader(w, r.Body, 5*1024*1024 + 64*1024)` (5 MiB photo + multipart overhead).
- `GET /api/defects/{id}/photos/{photoId}` is served with `Content-Type: <validated MIME>`, `Content-Disposition: inline`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store`.

### 6.5 New V2 REST Endpoints
- **`GET /api/defects/export.csv`**:
  - Supports the exact same filter query params as `GET /api/defects` (`status`, `priority`, `category`, `overdue`, `q`). Invalid filters return `400` JSON error envelope.
  - Returns `200 OK` with `Content-Type: text/csv; charset=utf-8` and `Content-Disposition: attachment; filename="siteinspect-defects.csv"`.
  - Columns: `ID,Title,Location,Category,Priority,Status,Assignee,DueDate,Overdue,Description,PhotoCount,CreatedAt,UpdatedAt`.
  - Protects against CSV formula injection by prefixing cells starting with `=`, `+`, `-`, `@`, `\t`, or `\r` with `'`.
- **`GET /api/defects/{id}/photos`**:
  - `200 OK`: `{"photos": [...]}` (never `null`, always `[]`), `400` invalid ID, `404` defect not found.
- **`POST /api/defects/{id}/photos`**:
  - Multipart field name: `photo`.
  - Validates file size (`1` to `5*1024*1024` bytes), sniffs magic bytes via `http.DetectContentType` (and WebP RIFF/WEBP check), allowing ONLY `image/jpeg`, `image/png`, `image/webp`. Rejects SVG, HTML, text, or unsupported types with `422 validation_error` (or `415` if not `multipart/form-data`).
  - Saves file under `uploadsDir` (default `uploads`, configurable via `UPLOADS_DIR` env var and `handler.NewAPIWithUploads(service, uploadsDir)` or `service.NewWithUploads(repo, uploadsDir)`) using a random 32-hex filename + safe extension (`.jpg`/`.png`/`.webp`). Never uses user-supplied path components.
  - `201 Created`: `{"photo": {...}}` with `Location: /api/defects/{id}/photos/{photoId}`.
- **`GET /api/defects/{id}/photos/{photoId}`**:
  - Streams validated photo file from `uploadsDir`. `400` invalid IDs, `404` if defect or photo not found.
- **`DELETE /api/defects/{id}/photos/{photoId}`**:
  - Deletes DB row and removes file from `uploadsDir` (best-effort if already missing). `204 No Content`, `400` invalid IDs, `404` if not found.
- **Note on `DELETE /api/defects/{id}`**:
  - Also removes any stored photo files for that defect from `uploadsDir` so orphaned files are not left behind.
- **`GET /api/defects/{id}/notes`**:
  - `200 OK`: `{"notes": [...]}` (newest first or oldest first — chronological oldest-first `ORDER BY id ASC` for an activity timeline; never `null`). `400` invalid ID, `404` defect not found.
- **`POST /api/defects/{id}/notes`**:
  - JSON body: `{"author": "...", "body": "..."}` (`DisallowUnknownFields()`, `author` optional, `body` required 1–1000 runes).
  - `201 Created`: `{"note": {...}}`.
  - Automatic audit note: whenever `PATCH /api/defects/{id}` changes `status`, the service records a `kind: "status_change"` note (e.g. `"Status changed from Open to In progress"`).

### 6.6 V2 Service & Repository Signatures
- `repository.DefectRepository` additions:
  - `ListPhotos(ctx context.Context, defectID int) ([]model.Photo, error)`
  - `GetPhoto(ctx context.Context, defectID, photoID int) (model.Photo, error)`
  - `CreatePhoto(ctx context.Context, p model.Photo) (model.Photo, error)`
  - `DeletePhoto(ctx context.Context, defectID, photoID int) (model.Photo, error)`
  - `ListNotes(ctx context.Context, defectID int) ([]model.Note, error)`
  - `CreateNote(ctx context.Context, n model.Note) (model.Note, error)`
- `service.DefectService`:
  - `New(repo repository.DefectRepository) *DefectService` (defaults `uploadsDir` to `"uploads"` — keeps existing callers compiling!)
  - `NewWithUploads(repo repository.DefectRepository, uploadsDir string) *DefectService`
  - `ListPhotos(ctx context.Context, defectID int) ([]model.Photo, error)`
  - `GetPhoto(ctx context.Context, defectID, photoID int) (model.Photo, string, error)` (returns photo metadata + absolute/safe file path)
  - `AddPhoto(ctx context.Context, defectID int, filename string, data []byte) (model.Photo, error)`
  - `DeletePhoto(ctx context.Context, defectID, photoID int) error`
  - `ListNotes(ctx context.Context, defectID int) ([]model.Note, error)`
  - `AddNote(ctx context.Context, defectID int, author, body string) (model.Note, error)`

### 6.7 V2 Contract Clarifications (Frozen)
- **Photo route matching in middleware**: Match exact 4-segment path `/api/defects/<single-non-empty-segment>/photos` on `POST` (not naive prefix/suffix) so only the photo upload route gets the `5 MiB + 64 KiB` multipart limit.
- **Photo size errors**: `> 5*1024*1024` bytes inside a valid multipart part returns `service.ErrFileTooLarge` → HTTP `413 payload_too_large` (same as `*http.MaxBytesError`). `0`-byte files or unsupported MIME types return `service.ErrValidation` → HTTP `422 validation_error`.
- **`DELETE /api/defects/{id}` photo cleanup**: `service.Delete` lists attached photos *before* calling `repo.Delete` (since `ON DELETE CASCADE` removes rows) and removes their files from `uploadsDir` only after `repo.Delete` succeeds.
- **Search (`q`) scope**: `ListFiltered` matches `q` case-insensitively across `title`, `location`, `description`, and `assignee`.
- **CSV export**: Uses `ListFiltered` (200-row cap consistent with register) and Go `encoding/csv` (RFC 4180 quoting) after prefixing any cell starting with `=`, `+`, `-`, `@`, `\t`, or `\r` with `'`.
- **`PATCH` rules**: `{"category": ""}` returns `422 validation_error` (default `"General"` is create-only). `{"due_date": ""}` and `{"assignee": ""}` clear those fields. Automatic `status_change` note is written *only* when `status` actually changes from its previous value.
- **Overdue boundary**: `due_date != ""` and `due_date < UTC today (YYYY-MM-DD)` and `status != "Resolved"` (today is not overdue; strict calendar dates via `time.Parse("2006-01-02", v)`).


---

## 7. V3 AI Crack Detection & Defect Suggestions Contract (`feat/ai-crack-detection`)

### 7.1 `Analysis` Model (`internal/model/defect.go`)
```json
{
  "id": 1,
  "defect_id": 4,
  "photo_id": 2,
  "engine": "local-cv",
  "crack_detected": true,
  "severity": "Moderate",
  "confidence": 0.78,
  "crack_coverage_pct": 4.2,
  "pattern": "Linear / Structural",
  "suggested_category": "Structural",
  "suggested_priority": "High",
  "safety_flag": true,
  "safety_note": "Potential structural cracking detected; arrange structural engineer inspection.",
  "summary": "Detected linear dark-ridge cracking across concrete surface; recommend gauge monitoring and epoxy assessment.",
  "recommendations": [
    "Measure crack width with a crack comparator card and record baseline.",
    "Install tell-tale crack monitors to check for active movement.",
    "Schedule structural engineer review before patching."
  ],
  "created_at": "2026-12-21 11:30:00"
}
```
Go struct `model.Analysis`:
- `ID int` (`json:"id"`)
- `DefectID int` (`json:"defect_id"`)
- `PhotoID int` (`json:"photo_id"`) — `0` when text-only (no photo attached)
- `Engine string` (`json:"engine"`) — `"local-cv"` or `"gemini-vision"`
- `CrackDetected bool` (`json:"crack_detected"`)
- `Severity string` (`json:"severity"`) — `"None"`, `"Hairline"`, `"Moderate"`, `"Severe"`
- `Confidence float64` (`json:"confidence"`) — `0.0` to `1.0`
- `CrackCoveragePct float64` (`json:"crack_coverage_pct"`) — `0.0` to `100.0`
- `Pattern string` (`json:"pattern"`)
- `SuggestedCategory string` (`json:"suggested_category"`) — valid Category enum
- `SuggestedPriority string` (`json:"suggested_priority"`) — `"Low"`, `"Medium"`, `"High"`
- `SafetyFlag bool` (`json:"safety_flag"`)
- `SafetyNote string` (`json:"safety_note"`)
- `Summary string` (`json:"summary"`)
- `Recommendations []string` (`json:"recommendations"`) — never `null`, always non-nil slice
- `CreatedAt string` (`json:"created_at"`)

### 7.2 Database Migration v2 -> v3 (`internal/repository/defect.go`)
`PRAGMA user_version` v2 -> v3 (idempotent):
```sql
CREATE TABLE IF NOT EXISTS defect_analyses (
    id INTEGER PRIMARY KEY,
    defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
    photo_id INTEGER NOT NULL DEFAULT 0,
    engine TEXT NOT NULL,
    crack_detected INTEGER NOT NULL DEFAULT 0,
    severity TEXT NOT NULL,
    confidence REAL NOT NULL DEFAULT 0,
    crack_coverage_pct REAL NOT NULL DEFAULT 0,
    pattern TEXT NOT NULL DEFAULT '',
    suggested_category TEXT NOT NULL DEFAULT 'General',
    suggested_priority TEXT NOT NULL DEFAULT 'Medium',
    safety_flag INTEGER NOT NULL DEFAULT 0,
    safety_note TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    recommendations_json TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_defect_analyses_defect_id ON defect_analyses(defect_id);
```

### 7.3 AI Analyzer Package (`internal/ai/analyzer.go`)
- Interface `Analyzer`:
  `Analyze(ctx context.Context, defect model.Defect, photoData []byte, contentType string) (model.Analysis, error)`
- `New(apiKey, modelName string) Analyzer`:
  - Always includes a pure-Go offline **Local CV Crack & Surface Analyzer** (`engine: "local-cv"`):
    - Decodes JPEG/PNG via stdlib `image/jpeg`, `image/png` (gracefully falls back to text+heuristic analysis for WebP or when `photoData` is empty).
    - Computes grayscale Sobel edge energy, dark-ridge crack pixel ratio, and linear connectivity to classify `crack_detected`, `severity` (`None`/`Hairline`/`Moderate`/`Severe`), `confidence`, `crack_coverage_pct`, and `pattern`.
    - Combines CV findings with defect text (`title`, `location`, `description`, `category`, `priority`) to recommend `suggested_category`, `suggested_priority`, `safety_flag`/`safety_note`, `summary`, and 3–5 concrete construction remediation `recommendations`.
  - When `apiKey != ""` (from `GEMINI_API_KEY` env var; optional `GEMINI_MODEL`, default `"gemini-2.5-flash"`), calls Gemini Vision API with 15s timeout and falls back cleanly to `local-cv` on network/API/parse error.

### 7.4 REST API Endpoints (`internal/handler/api.go`)
- **`POST /api/defects/{id}/analyze`**:
  - Protected by existing `/api/...` middleware (`Content-Type: application/json`, `X-CSRF-Token`, 8 KiB limit, rate limiter).
  - Body: `{}` or `{"photo_id": 123}` (`DisallowUnknownFields()`). If `photo_id` is omitted or `0`, uses the defect's latest attached photo (if any), or runs text-only suggestions if the defect has no photos yet. If `photo_id > 0` does not belong to defect `{id}`, returns `404 not_found`. If `photo_id < 0`, returns `400 bad_request`.
  - Saves the result in `defect_analyses` and returns `200 OK` with `{"analysis": {...}}`.
- **`GET /api/defects/{id}/analysis`**:
  - Returns the latest saved analysis for defect `{id}`: `200 OK` with `{"analysis": {...}}` (or `{"analysis": null}` if none saved yet). `400` invalid ID, `404` defect not found.

### 7.5 Repository & Service Signatures
- `repository.DefectRepository` additions:
  - `SaveAnalysis(ctx context.Context, a model.Analysis) (model.Analysis, error)`
  - `LatestAnalysis(ctx context.Context, defectID int) (*model.Analysis, error)` (returns `nil, nil` if defect exists with no analyses yet; `nil, ErrNotFound` if defect does not exist).
- `service.DefectService`:
  - `NewWithDeps(repo repository.DefectRepository, uploadsDir string, analyzer ai.Analyzer) *DefectService` (existing `New` and `NewWithUploads` keep working and default to `ai.New("", "")`).
  - `AnalyzeDefect(ctx context.Context, defectID, photoID int) (model.Analysis, error)`
  - `LatestAnalysis(ctx context.Context, defectID int) (*model.Analysis, error)`
