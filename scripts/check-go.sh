#!/usr/bin/env bash
# Shared by the host and container paths in check.sh.
set -euo pipefail
scratch="${1:?Run ./scripts/check.sh}"
export GOWORK=off
go version
go mod download
go mod verify
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
go vet ./...
go test ./...
go test -race ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o "$scratch/latch-linux-amd64" ./cmd/latch

echo 'Checking CLI upgrade compatibility'
(
  cd "$scratch/previous"
  cli=./cmd/latch
  if [[ ! -d "$cli" ]]; then cli=./cmd/baxter; fi
  go build -o "$scratch/before" "$cli"
)
go build -o "$scratch/after" ./cmd/latch
./scripts/upgrade-preservation-smoke.sh --before "$scratch/before" --after "$scratch/after"
