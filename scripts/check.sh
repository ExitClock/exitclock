#!/usr/bin/env bash
# Every automated check of this repo. CI and the Claude Code Stop hook both run this file.
set -euo pipefail
cd "$(dirname "$0")/.."

unformatted=$(gofmt -l .)
[ -z "$unformatted" ] || { echo "gofmt needed: $unformatted"; exit 1; }
go vet ./...
go test -race ./...

# Browser build, then one report generated through it in Node.
web=$(mktemp -d)
trap 'rm -rf "$web"' EXIT
GOOS=js GOARCH=wasm go vet ./cmd/exitclock-wasm
GOOS=js GOARCH=wasm go build -o "$web/exitclock.wasm" ./cmd/exitclock-wasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$web/"
node web/smoke.mjs "$web" testdata/cur2/sample.csv
