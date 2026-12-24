# Stage 1: Build SiteInspect binary with CGO enabled for SQLite.
FROM golang:1.25-bookworm AS builder

ENV CGO_ENABLED=1

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/siteinspect ./cmd/server

# Stage 2: Minimal runtime image with Poppler (pdftoppm) and SQLite CLI.
FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        poppler-utils \
        sqlite3 \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 --system siteinspect \
    && useradd --uid 10001 --gid 10001 --system --no-create-home --shell /usr/sbin/nologin siteinspect

WORKDIR /app

COPY --from=builder /out/siteinspect /app/siteinspect
COPY templates/ /app/templates/
COPY static/ /app/static/

RUN install -d -o siteinspect -g siteinspect -m 0750 /app/data /app/uploads

USER siteinspect

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app/siteinspect", "-healthcheck", "-healthcheck-url", "http://127.0.0.1:8080/healthz"]

ENTRYPOINT ["/app/siteinspect"]
