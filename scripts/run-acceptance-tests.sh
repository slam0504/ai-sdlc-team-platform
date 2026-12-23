#!/usr/bin/env bash
set -uo pipefail

if [ "$#" -lt 1 ]; then
  echo "usage: run-acceptance-tests.sh <junit_dir> [go_test_pkg_pattern...]" >&2
  exit 2
fi

JUNIT_DIR="$1"
shift
mkdir -p "$JUNIT_DIR"

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH:-}"
export PYTHONDONTWRITEBYTECODE=1

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PKGS=("$@")
if [ "${#PKGS[@]}" -eq 0 ]; then
  PKGS=("./...")
fi

GO_JSON_TMP="$(mktemp)"
trap 'rm -f "$GO_JSON_TMP"' EXIT

GO_STATUS=0
(cd "$REPO_ROOT/backend" && go test -json -count=1 "${PKGS[@]}" > "$GO_JSON_TMP") || GO_STATUS=$?

python3 "$REPO_ROOT/scripts/go-test-junit.py" "$JUNIT_DIR/go-junit.xml" < "$GO_JSON_TMP" || {
  echo "failed to generate go-junit.xml" >&2
  exit 1
}

PW_STATUS=0
if [ -f "$REPO_ROOT/frontend/playwright.config.ts" ] && [ -d "$REPO_ROOT/frontend/node_modules" ] && [ "${SKIP_PLAYWRIGHT:-0}" != "1" ]; then
  (
    cd "$REPO_ROOT/frontend" \
    && PLAYWRIGHT_JUNIT_OUTPUT_NAME="$JUNIT_DIR/playwright-junit.xml" \
       npx playwright test --reporter=junit
  ) || PW_STATUS=$?
fi

if [ "$GO_STATUS" -ne 0 ]; then
  exit "$GO_STATUS"
fi
exit "$PW_STATUS"
