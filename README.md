# SiteInspect

A Go defect tracker with a responsive landing page, report form, SQLite persistence, structured logs, and security middleware.

## Run

Requires Go 1.25 or newer, CGO enabled, and a C compiler (GCC or Clang) for the SQLite driver.

```sh
go run ./cmd/server
```

Open http://127.0.0.1:8080. Report a defect at `/defects`. Records are saved to `data/siteinspect.db`; the embedded schema is applied automatically. The register displays the latest 200 observations. Demo records are no longer inserted. Run from the project root so templates and CSS can be loaded.

```sh
go test ./...
go vet ./...
go build -o bin/siteinspect ./cmd/server
./bin/siteinspect
```

Stop with Ctrl+C. The server drains active requests before closing SQLite.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `127.0.0.1:8080` | Listen address |
| `SITE_ORIGIN` | `http://` + `ADDR` | Exact browser origin, no trailing slash |
| `DATABASE_PATH` | `data/siteinspect.db` | SQLite file |
| `APP_USER` | `inspector` | Optional Basic authentication username |
| `APP_PASSWORD` | unset | Authentication password, at least 16 characters |

For another local port, set `ADDR=127.0.0.1:8090`. To enable authentication locally, set `APP_PASSWORD` in your environment before launching. Keep secrets outside the repository and out of shell history.

Local development is loopback-only by default, with no login. For remote access, use a TLS reverse proxy, set `SITE_ORIGIN` to the public HTTPS origin and enable authentication with `APP_PASSWORD`. Non-loopback listeners refuse to start without HTTPS origin configuration and a password. The Go listener speaks HTTP: restrict it to the proxy using loopback binding or firewall rules; never expose it directly. Preserve the public Host header. Forwarded headers are not trusted. HTTPS configuration enables Secure cookies and HSTS. Basic authentication is a single shared account, not user roles or a multi-user identity system.

## Security middleware

`internal/middleware` provides request logging/recovery, exact Host and Origin validation, signed CSRF form tokens, SameSite Strict/HttpOnly cookies, optional constant-time Basic authentication, a restrictive Content Security Policy, frame protection, no-sniff headers and no-store caching. Unsafe requests have an 8 KiB body limit and a global write limiter (one per second, burst 20, per process). Header sizes and server timeouts are bounded. CSRF tokens expire on restart; reload any old form. The limiter is a small-installation safeguard, not distributed abuse protection.

Defect text is validated on the server, SQL uses bound parameters, and Go templates escape submitted values. Only the explicitly registered CSS asset is served. Uploads and database files are never served. New database files use private permissions. Back up the database with SQLite's backup tooling or after stopping the server; do not commit inspection data.

Authentication, HTTPS and proxy configuration remain deployment responsibilities. Photo uploads, editing, user roles and a complete audit history are not implemented.

## Logs

JSON logs go to standard output. Requests include method, path, status, response bytes and duration. Server/database errors and recovered panics are logged without exposing their details in responses. Creation logs include the record ID, not inspection text. Headers, query strings, form tokens, passwords and request bodies are not logged.

```sh
go run ./cmd/server > siteinspect.log 2>&1
```

Restart after changing code. Manage log retention and rotation externally.

## Structure

```text
cmd/server/            Startup, configuration, routes, graceful shutdown
internal/handler/      HTML pages and defect creation
internal/middleware/   Security checks, request logs and recovery
internal/model/        Defect model
internal/repository/   SQLite persistence and repository interface
internal/service/      Validation and application logic
database/              Embedded initial schema
templates/             Readable HTML templates
static/css/            Responsive CSS
static/js/             Reserved for scripts
uploads/               Reserved; no upload endpoint
```

Future database changes need versioned migrations; the initial `CREATE TABLE IF NOT EXISTS` schema does not alter existing columns. Next features: status updates, filters, then validated photo uploads.
