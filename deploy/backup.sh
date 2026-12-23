#!/usr/bin/env bash
set -euo pipefail
umask 077

DATABASE_PATH="${DATABASE_PATH:-data/siteinspect.db}"
UPLOADS_DIR="${UPLOADS_DIR:-uploads}"
BACKUP_DIR="${BACKUP_DIR:-backups}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"

if ! [[ "$RETENTION_DAYS" =~ ^[0-9]+$ ]]; then
  echo "Error: RETENTION_DAYS must be a non-negative integer (got '$RETENTION_DAYS')." >&2
  exit 1
fi

mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

HAS_CONTENT=0

if [[ -f "$DATABASE_PATH" ]]; then
  if ! command -v sqlite3 >/dev/null 2>&1; then
    echo "Error: sqlite3 is required for online database backups." >&2
    exit 1
  fi
  sqlite3 "$DATABASE_PATH" ".backup '$TMP_DIR/siteinspect.db'"
  HAS_CONTENT=1
else
  echo "Warning: database file '$DATABASE_PATH' not found; skipping database backup." >&2
fi

if [[ -d "$UPLOADS_DIR" ]]; then
  cp -a "$UPLOADS_DIR" "$TMP_DIR/uploads"
  HAS_CONTENT=1
else
  echo "Warning: uploads directory '$UPLOADS_DIR' not found; skipping uploads backup." >&2
fi

if [[ "$HAS_CONTENT" -eq 0 ]]; then
  echo "Error: neither database nor uploads directory exists; aborting backup." >&2
  exit 1
fi

TIMESTAMP="$(date +%Y%m%d-%H%M%S)"
ARCHIVE_PATH="$BACKUP_DIR/siteinspect-${TIMESTAMP}.tar.gz"

tar -C "$TMP_DIR" -czf "$ARCHIVE_PATH" .
chmod 600 "$ARCHIVE_PATH"
tar -tzf "$ARCHIVE_PATH" >/dev/null

# Prune archives older than RETENTION_DAYS days.
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'siteinspect-*.tar.gz' -mtime +"$RETENTION_DAYS" -delete

# Optional offsite sync hook (uncomment and configure remote):
# rclone copy "$ARCHIVE_PATH" remote:siteinspect-backups/

echo "Backup complete: $ARCHIVE_PATH"
