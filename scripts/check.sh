#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "==> [1/6] Architecture & hygiene guardrails"
if grep -rnE "Phase [0-9]|ADR-|Milestone|milestone" frontend/src/ builtin-plugins/ >/dev/null 2>&1; then
  echo "ERROR: internal development jargon found in user-facing frontend/plugin files:"
  grep -rnE "Phase [0-9]|ADR-|Milestone|milestone" frontend/src/ builtin-plugins/
  exit 1
fi
if grep -rnE "http\.DefaultClient|http\.Get\(|&http\.Client" internal/ main.go --exclude="*_test.go" | grep -v "^internal/netutil/" >/dev/null 2>&1; then
  echo "ERROR: raw http.Client/DefaultClient used outside internal/netutil:"
  grep -rnE "http\.DefaultClient|http\.Get\(|&http\.Client" internal/ main.go --exclude="*_test.go" | grep -v "^internal/netutil/"
  exit 1
fi
if grep -rn 'import "C"' internal/ main.go >/dev/null 2>&1; then
  echo "ERROR: CGO import detected; MyBox must remain pure Go (CGO_ENABLED=0)"
  exit 1
fi

echo "==> [2/6] Frontend typecheck & production build"
(cd frontend && npm run build)

echo "==> [3/6] Go vet"
go vet ./...

echo "==> [4/6] Go unit tests (uncached, with race detector)"
go test -race -count=1 ./...

echo "==> [5/6] Cross-platform pure-Go builds (host + windows/amd64 + linux/amd64)"
mkdir -p build
CGO_ENABLED=0 go build -o build/mybox .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o build/mybox-windows-amd64.exe .
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o build/mybox-linux-amd64 .

echo "==> [6/6] OINK companion docs build check"
(
  cd docs
  export GOWORK=off HUGO_MODULE_WORKSPACE=off
  unset HUGO_MODULE_REPLACEMENTS
  hugo --cleanDestinationDir --gc --minify --environment production --printPathWarnings
)

echo "ALL CHECKS PASSED"
