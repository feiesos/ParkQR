#!/usr/bin/env bash
# Runs the Go server from the repo root, loading .env when present.
set -euo pipefail

cd "$(dirname "$0")/../server"

if [[ -f ../.env ]]; then
  set -a
  # shellcheck disable=SC1091
  source ../.env
  set +a
fi

exec go run ./cmd/parkqr
