# Security Best Practices Report

Updated: 2026-02-13

This historical review covers the retired daemon. Paths refer to the [source tree at the time of the report](https://github.com/Electric-Coding-LLC/latch/tree/fb743e5a0ba17e99384879be00d27cbf016f7695).

## Executive Summary
The previously reported daemon/API hardening gaps are now addressed. Based on current code and CI configuration, I did not identify any active Critical, High, or Medium findings in the reviewed scope.

## Scope
- Language/framework reviewed: Go (`net/http`) backend/daemon + GitHub Actions CI.
- Key evidence files:
  - [Daemon entry point under `cmd/`](https://github.com/Electric-Coding-LLC/latch/tree/fb743e5a0ba17e99384879be00d27cbf016f7695/cmd)
  - `internal/daemon/ipc.go`
  - `internal/daemon/auth.go`
  - `internal/daemon/handlers.go`
  - `internal/daemon/status.go`
  - `internal/daemon/daemon.go`
  - `internal/crypto/crypto.go`
  - `.github/workflows/ci.yml`
  - `.github/workflows/release.yml`
  - `go.mod`

## Active Findings
No active findings in this pass.

## Resolved Findings

### [SBP-001] Privileged daemon API unauthenticated + unsafe remote binding
Status: Resolved
- Evidence:
  - Loopback-only by default with explicit remote opt-in: `internal/daemon/ipc.go:11`
  - The daemon rejects remote mode without a token in `main.go` at line 43.

### [SBP-002] HTTP server missing timeout/header-size hardening
Status: Resolved
- Evidence:
  - Explicit timeout/header limits configured: `internal/daemon/daemon.go:109`, `internal/daemon/daemon.go:110`, `internal/daemon/daemon.go:111`, `internal/daemon/daemon.go:112`, `internal/daemon/daemon.go:113`

### [SBP-003] No request-body size limits on restore JSON endpoints
Status: Resolved
- Evidence:
  - Request body limit constant and `http.MaxBytesReader` usage: `internal/daemon/handlers.go:19`, `internal/daemon/handlers.go:292`

### [SBP-004] Static global passphrase KDF salt
Status: Resolved (legacy compatibility retained)
- Evidence:
  - Random per-install KDF salt generation and validation: `internal/crypto/crypto.go:40`, `internal/crypto/crypto.go:48`
  - Persisted/loaded install salt in daemon and CLI derivation paths: `internal/daemon/backup.go:131`, `internal/cli/helpers.go:163`

### [SBP-005] CI toolchain lag and missing vulnerability scan
Status: Resolved
- Evidence:
  - Toolchain aligned to `1.24.x` in CI/release: `.github/workflows/ci.yml:19`, `.github/workflows/release.yml:17`
  - `govulncheck` added to CI/release: `.github/workflows/ci.yml:22`, `.github/workflows/release.yml:20`
  - Module Go version aligned: `go.mod:3`

### [SBP-006] Read endpoints unauthenticated in remote IPC mode
Status: Resolved
- Evidence:
  - Shared IPC auth middleware now gates all `/v1/*` routes when a token is configured: `internal/daemon/auth.go:11`, `internal/daemon/handlers.go:23`, `internal/daemon/handlers.go:27`, `internal/daemon/handlers.go:28`, `internal/daemon/handlers.go:29`

## Validation Performed
- `go test ./...` (pass)
- `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` (no vulnerabilities found)
