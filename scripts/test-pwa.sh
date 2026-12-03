#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PWA_DIR="${REPO_ROOT}/tests/pwa"

echo "==> Running PWA JS unit tests (node --test)..."
node --test "${PWA_DIR}/unit/"*.test.mjs

if [[ "${SKIP_E2E:-0}" == "1" ]]; then
  echo "==> SKIP_E2E=1 set; skipping Playwright E2E tests."
  exit 0
fi

cd "${PWA_DIR}"
if [[ ! -d node_modules ]]; then
  echo "==> Installing Playwright dev dependencies..."
  npm install
fi

echo "==> Running Playwright E2E browser tests..."
npm run test:e2e "$@"
