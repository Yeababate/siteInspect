# SiteInspect

SiteInspect is a Go field-inspection and defect-tracking application backed by SQLite, server-rendered HTML templates, interactive PDF/image floor plan pinning, pure-Go PDF report generation, and mobile-friendly PWA photo capture.

## Overview & Key Features

- **Public landing page (`/`)**: Product overview and entry point that links to workspace login or initial setup.
- **4-role RBAC**: Role-based access control supporting `admin`, `inspector`, `contractor`, and `viewer` accounts.
- **Team onboarding & password recovery (`/team`, `/setup`, `/login`, `/invite`, `/forgot-password`, `/reset-password`)**: First-run admin setup, single-use expiring email invite tokens, and self-service SMTP password resets.
- **Inspection overview, defect register & focused print view (`/overview`, `/defects`, `/reports/print`)**: Project switching, clickable KPI shortcuts, status transitions, sorting and pagination (`limit`/`offset`), inspection notes, photo attachments with live upload progress, and filtered reporting.
- **Interactive floor plan pinning (`/floor-plans`)**: Upload image or PDF floor plans (PDF first-page rendering via `/usr/bin/pdftoppm` from `poppler-utils`), pin new or existing defects directly on plans, and navigate/pin via pointer, touch pinch-zoom, or keyboard crosshair.
- **Pure-Go PDF & CSV exports (`/api/defects/export.pdf`, `/api/defects/export.csv`)**: Generates formatted PDF reports in pure Go with batch-loaded defect photos and pinned floor plan maps, plus CSV exports.
- **Online-first Mobile PWA & camera capture (`/manifest.webmanifest`, `/sw.js`, `/static/offline.html`)**: Installable web app manifest (SVG + PNG 192/512 + Apple Touch Icon), cached static shell with offline fallback page, live online/offline status banner, local `localStorage` draft preservation for unsent forms/notes, and rear-camera photo capture (`capture="environment"`). Records and uploads require connectivity to sync to the server.

## Local Development Quick Start

### Prerequisites

- **Go 1.25+** with `CGO_ENABLED=1` and a C compiler (`gcc` or `clang`) for `github.com/mattn/go-sqlite3`
- **`poppler-utils`** providing `/usr/bin/pdftoppm` for PDF floor plan conversion
- **`sqlite3`** CLI (recommended for database inspection and online backups)

### Run locally

```sh
cp .env.example .env
CGO_ENABLED=1 go run ./cmd/server
```

Open `http://127.0.0.1:8080`.

Key routes:
- `/` — Public landing page
- `/setup` — Initial admin account setup (when no users exist yet)
- `/login` — Sign in to the workspace
- `/overview` — Project summary and inspection metrics
- `/defects` — Defect register, detail drawer, photos, notes, and exports
- `/floor-plans` — Upload floor plans and pin defects
- `/team` — User management and email invitations (admin)

Records are stored in `data/siteinspect.db` with automatic schema migrations, and uploaded photos/floor plans are stored in `uploads/`. Run from the repository root so `templates/` and `static/` assets resolve cleanly.

## Configuration

SiteInspect reads environment variables from the process environment and loads `.env` from the working directory if present (without overwriting already-set environment variables).

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `127.0.0.1:8080` | TCP listen address (`host:port`) |
| `SITE_ORIGIN` | `http://` + `ADDR` | Exact browser origin without trailing slash (`https://...` required for non-loopback listeners) |
| `DATABASE_PATH` | `data/siteinspect.db` | SQLite database file path |
| `UPLOADS_DIR` | `uploads` | Directory for defect photos and floor plans |
| `APP_USER` | `inspector` | Initial bootstrap admin username when `APP_PASSWORD` is set |
| `APP_PASSWORD` | unset | Initial bootstrap admin password (at least 8 characters if set) |
| `SMTP_HOST` | unset | SMTP server hostname for invite and password-reset emails |
| `SMTP_PORT` | `587` | SMTP server port (`465` uses implicit TLS; other ports upgrade via `STARTTLS` when advertised) |
| `SMTP_USER` | unset | SMTP authentication username |
| `SMTP_PASS` | unset | SMTP authentication password |
| `SMTP_FROM` | unset | Sender email address (e.g., `SiteInspect <noreply@example.com>`) |
| `SITE_DOMAIN` | unset | Public domain used by Caddy in `deploy/Caddyfile` and `docker-compose.yml` |

> **Important:** When `ADDR` is non-loopback (such as `0.0.0.0:8080` in Docker), `SITE_ORIGIN` **must** use `https://` and match the public hostname served by your TLS reverse proxy.

## Production Deployment

SiteInspect speaks plain HTTP internally and relies on Caddy to terminate TLS, obtain/renew certificates automatically, and preserve the public `Host` header. Never expose port `8080` directly to the public internet.

### Option 1: Docker Compose + Caddy (Automatic HTTPS)

1. Point your domain's `A`/`AAAA` DNS records to your VPS and open ports `80` and `443` (TCP + UDP for HTTP/3).
2. Create a production `.env` file in the repository root:

   ```sh
   SITE_DOMAIN=inspect.example.com
   SITE_ORIGIN=https://inspect.example.com
   APP_USER=admin
   APP_PASSWORD=change-this-strong-password
   # Optional SMTP for team invites & password resets:
   SMTP_HOST=smtp.example.com
   SMTP_PORT=587
   SMTP_USER=apikey
   SMTP_PASS=your-smtp-secret
   SMTP_FROM=SiteInspect <noreply@example.com>
   ```

3. Prepare persistent host directories owned by the container's non-root user (`uid 10001`):

   ```sh
   mkdir -p data uploads
   chown -R 10001:10001 data uploads
   ```

4. Build and start the stack:

   ```sh
   docker compose up -d --build
   ```

`docker-compose.yml` keeps `siteinspect` on the internal Compose network (`expose: ["8080"]`) with a read-only root filesystem, `/tmp` tmpfs, and `no-new-privileges:true`, while `caddy` proxies `https://$SITE_DOMAIN` with a `30MB` request body limit (supporting 25 MiB floor plans and 20 MiB photos).

### Option 2: Bare-Metal `systemd` + Caddy

1. Install runtime dependencies on the host (`poppler-utils`, `sqlite3`, `ca-certificates`, and `caddy`).
2. Create a dedicated system user and application layout:

   ```sh
   sudo useradd --system --no-create-home --shell /usr/sbin/nologin siteinspect
   sudo mkdir -p /opt/siteinspect/bin /opt/siteinspect/data /opt/siteinspect/uploads /etc/siteinspect
   ```

3. Build the binary (`CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o bin/siteinspect ./cmd/server`) and copy `bin/siteinspect`, `templates/`, and `static/` into `/opt/siteinspect/`. Set ownership:

   ```sh
   sudo chown -R root:siteinspect /opt/siteinspect
   sudo chown -R siteinspect:siteinspect /opt/siteinspect/data /opt/siteinspect/uploads
   sudo chmod 0750 /opt/siteinspect/data /opt/siteinspect/uploads
   ```

4. Create `/etc/siteinspect/siteinspect.env` (`chmod 0640`, `root:siteinspect`) with `ADDR=127.0.0.1:8080`, `SITE_ORIGIN=https://inspect.example.com`, `DATABASE_PATH=/opt/siteinspect/data/siteinspect.db`, `UPLOADS_DIR=/opt/siteinspect/uploads`, and your `APP_*` / `SMTP_*` variables.
5. Install and start the hardened systemd unit:

   ```sh
   sudo cp deploy/siteinspect.service /etc/systemd/system/siteinspect.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now siteinspect
   ```

6. Configure host Caddy using `deploy/Caddyfile`, changing `reverse_proxy siteinspect:8080` to `reverse_proxy 127.0.0.1:8080`, set `SITE_DOMAIN` for Caddy's environment, and reload Caddy (`sudo systemctl reload caddy`).

## Automated Daily Backups

`deploy/backup.sh` performs a consistent online SQLite backup (`sqlite3 ... ".backup ..."`) while the server is running, archives `uploads/` alongside the database into a `chmod 600` `.tar.gz` file, verifies archive readability with `tar -tzf`, and prunes backups older than `RETENTION_DAYS` (default `14`).

Run manually:

```sh
./deploy/backup.sh
```

Configurable environment variables for `deploy/backup.sh`:
- `DATABASE_PATH` (default: `data/siteinspect.db`)
- `UPLOADS_DIR` (default: `uploads`)
- `BACKUP_DIR` (default: `backups`)
- `RETENTION_DAYS` (default: `14`)

Example daily cron job (runs at 02:15 UTC):

```cron
15 2 * * * cd /opt/siteinspect && DATABASE_PATH=/opt/siteinspect/data/siteinspect.db UPLOADS_DIR=/opt/siteinspect/uploads BACKUP_DIR=/opt/siteinspect/backups /opt/siteinspect/deploy/backup.sh >> /var/log/siteinspect-backup.log 2>&1
```

(Adjust paths if running from a Docker Compose checkout; `deploy/backup.sh` also includes a commented `rclone` hook for offsite S3/object-storage sync.)

### Restore from a backup

1. Stop SiteInspect (`docker compose stop siteinspect` or `sudo systemctl stop siteinspect`).
2. Extract the chosen archive into a temporary directory and replace `siteinspect.db` and `uploads/` (removing any stale `-wal`/`-shm` files for the old DB before starting):

   ```sh
   mkdir -p /tmp/siteinspect-restore
   tar -xzf backups/siteinspect-YYYYMMDD-HHMMSS.tar.gz -C /tmp/siteinspect-restore
   rm -f data/siteinspect.db-wal data/siteinspect.db-shm
   cp /tmp/siteinspect-restore/siteinspect.db data/siteinspect.db
   rsync -a --delete /tmp/siteinspect-restore/uploads/ uploads/
   ```

3. Verify permissions (`chown -R 10001:10001 data uploads` for Docker, or `siteinspect:siteinspect` for systemd) and start the service.

## Security Highlights

- **Exact Host & Origin checks**: Validates `Host` against `SITE_ORIGIN`, rejects mismatched `Origin` headers and `Sec-Fetch-Site: cross-site` requests.
- **CSRF & session cookies**: HMAC-signed CSRF tokens (per-process key rotated on restart) paired with `HttpOnly`, `SameSite=Strict` cookies (`__Host-` prefix over HTTPS) and server-side sessions.
- **Strict HTTP headers**: Restrictive Content Security Policy (`default-src 'none'`), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `Cache-Control: no-store`, and `Strict-Transport-Security` when `SITE_ORIGIN` is `https://`.
- **Bounded requests & rate limiting**: 8 KiB body cap on standard mutations, 20 MiB + 64 KiB cap on defect photo uploads, 25 MiB + 64 KiB cap on floor plan uploads, and per-process write rate limiting.
- **SQL & template safety**: Parameterized SQLite queries and Go `html/template` auto-escaping.

## Verification

Run from the repository root (`CGO_ENABLED=1` required for SQLite):

```sh
CGO_ENABLED=1 go test -count=1 ./...
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go build -o bin/siteinspect ./cmd/server
```
