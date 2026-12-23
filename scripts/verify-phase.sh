#!/usr/bin/env bash
set -euo pipefail

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH:-}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

echo "=== gofmt check ==="
UNFORMATTED="$(gofmt -l "$REPO_ROOT/backend")"
if [ -n "$UNFORMATTED" ]; then
  echo "Unformatted Go files:" >&2
  echo "$UNFORMATTED" >&2
  exit 1
fi

echo "=== go vet ==="
(cd "$REPO_ROOT/backend" && go vet ./...)

echo "=== go test -race ==="
(cd "$REPO_ROOT/backend" && go test -race -count=1 ./...)

echo "=== phase verification passed ==="
