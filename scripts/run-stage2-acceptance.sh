#!/usr/bin/env bash
set -uo pipefail

if [ "$#" -lt 1 ]; then
  echo "usage: run-stage2-acceptance.sh <junit_dir>" >&2
  exit 2
fi

JUNIT_DIR="$1"
mkdir -p "$JUNIT_DIR" && JUNIT_DIR="$(cd "$JUNIT_DIR" && pwd)" || exit 1

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH:-}"
export PYTHONDONTWRITEBYTECODE=1
if [ -n "${AC_RUN_DIR:-}" ]; then
  export AC_RUN_DIR
fi

SCOPE="${STAGE2_SCOPE:-all}"
case "$SCOPE" in
  backend|frontend|all)
    ;;
  *)
    echo "invalid STAGE2_SCOPE: $SCOPE (expected backend, frontend, or all)" >&2
    exit 2
    ;;
esac

if [ "$SCOPE" = "frontend" ] && [ "${SKIP_PLAYWRIGHT:-0}" = "1" ]; then
  echo "STAGE2_SCOPE=frontend cannot be combined with SKIP_PLAYWRIGHT=1" >&2
  exit 2
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

GO_STATUS=0
if [ "$SCOPE" = "backend" ] || [ "$SCOPE" = "all" ]; then
  TMP_DIR="$REPO_ROOT/.scratch/tmp"
  mkdir -p "$TMP_DIR" || exit 1
  GO_JSON_TMP="$(mktemp "$TMP_DIR/go-test-json.XXXXXX")" || exit 1
  trap 'rm -f "${GO_JSON_TMP:-}"; rmdir "$TMP_DIR" "$REPO_ROOT/.scratch" 2>/dev/null || true' EXIT

  (cd "$REPO_ROOT/backend" && go test -json -count=1 -run '^TestS2_' ./internal/e2e/... > "$GO_JSON_TMP") || GO_STATUS=$?

  python3 "$REPO_ROOT/scripts/go-test-junit.py" "$JUNIT_DIR/go-junit.xml" < "$GO_JSON_TMP" || {
    echo "failed to generate go-junit.xml" >&2
    exit 1
  }
fi

PW_STATUS=0
if [ "$SCOPE" = "frontend" ] || [ "$SCOPE" = "all" ]; then
  if [ "${SKIP_PLAYWRIGHT:-0}" != "1" ]; then
    if [ ! -f "$REPO_ROOT/frontend/playwright.config.ts" ] || [ ! -d "$REPO_ROOT/frontend/node_modules" ]; then
      echo "frontend playwright environment is missing (playwright.config.ts or node_modules)" >&2
      exit 1
    fi
    (
      cd "$REPO_ROOT/frontend" \
      && PLAYWRIGHT_JUNIT_OUTPUT_NAME="$JUNIT_DIR/playwright-junit.xml" \
         npx playwright test e2e/stage2-workspace.spec.ts --reporter=junit
    ) || PW_STATUS=$?
  fi
fi

if [ "$GO_STATUS" -ne 0 ]; then
  exit "$GO_STATUS"
fi
exit "$PW_STATUS"
