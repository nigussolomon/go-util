#!/usr/bin/env bash
# go-util-demo local runner.
#
# What it does:
#   1. loads .env (creating it from .env.example on first run)
#   2. starts dev infrastructure with docker compose when available
#   3. builds and runs the API
#   4. in dev mode, watches source files and restarts the API on change
#
# Stop with Ctrl-C — the trap below stops the API child process too.
set -euo pipefail

cd "$(dirname "$0")"

# --- environment -----------------------------------------------------------
# The Go process reads env vars directly; Docker Compose reads the same .env.
if [ ! -f .env ]; then
  cp .env.example .env
  echo "created .env from .env.example — review it before production use"
fi
set -a
source .env
set +a

# --- infrastructure ---------------------------------------------------------
# Postgres / MinIO (and optional profiles) are defined in docker-compose.yml.
# Projects generated with SQLite and no object storage skip this entirely.
if [ -f docker-compose.yml ]; then
  echo "starting dev services..."
  docker compose up -d
fi

# --- build / run ------------------------------------------------------------
# Fresh projects have no go.sum yet; resolve modules once before building.
if [ ! -f go.sum ]; then
  echo "resolving modules (go mod tidy)..."
  go mod tidy
fi

# The binary lives under .run/ so the watcher never sees its own output.
BIN=".run/go-util-demo"
mkdir -p .run
APP_PID=""

build_and_run() {
  echo "building go-util-demo..."
  if ! go build -o "$BIN" .; then
    echo "build failed — waiting for next change..."
    return 1
  fi
  "$BIN" &
  APP_PID=$!
}

stop_app() {
  if [ x"$APP_PID" != x ]; then
    kill "$APP_PID" 2>/dev/null || true
    wait "$APP_PID" 2>/dev/null || true
    APP_PID=""
  fi
}

trap stop_app EXIT INT TERM

build_and_run

# --- dev auto-refresh -------------------------------------------------------
# Only dev mode watches; production runs stay simple. Editing a .go file,
# .env, go.mod or go.sum triggers a clean rebuild and restart.
case "${APP_ENV:-}" in
  dev|development)
  echo "dev watch enabled — edit a .go/.env/go.mod/go.sum file to restart"
  while true; do
    sleep 1
    if find . -path ./.run -prune -o -path ./.git -prune -o -path ./docs -prune -o -path ./clients -prune -o \
        -type f \( -name '*.go' -o -name '.env' -o -name 'go.mod' -o -name 'go.sum' \) \
        -newer "$BIN" -print -quit | grep -q .; then
      echo "change detected — restarting..."
      stop_app
      build_and_run || true
      touch "$BIN"
    fi
  done
  ;;
*)
  # Production: just wait for the API process.
  ;;
esac

wait "$APP_PID"
