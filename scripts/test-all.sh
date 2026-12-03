#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${REPO_ROOT}"

echo "==> Running Go vet & unit tests..."
go vet ./...
go test -race -count=1 ./internal/... ./web/...

echo "==> Running PWA JS unit & Playwright E2E tests..."
"${REPO_ROOT}/scripts/test-pwa.sh" "$@"
