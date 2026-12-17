# Baxter

Baxter is a Go CLI for encrypted application recovery on macOS. A per-user launch agent runs a single command. The legacy file CLI still reads and writes its own format.

## Checks

Run `go test ./...`, `go test -race ./...`, `go vet ./...` and `govulncheck ./...`. Install the SQLite CLI for the application tests. On macOS run `./scripts/smoke-launchd.sh` using only its isolated job.

## Architecture

- `cmd/baxter` calls `internal/cli` for application jobs, status and legacy commands.
- `internal/application` stages a stable source, runs a native exporter against that copy, verifies its inventory and SQLite identity, and manages application repositories.
- `internal/backup` scans files, deduplicates content and publishes encrypted manifests. Application exports require all entries.
- `internal/crypto`, `internal/recovery`, `internal/recoverycache` and `internal/storage` handle encryption, metadata, legacy cache hydration and local/S3 objects.
- `internal/config` and `internal/state` resolve TOML settings and private job state.

Never use live workspaces, accounts, secrets or real backups in tests. Review failure behavior before any publication or deletion. Use a dedicated repository for each application and keep samples synthetic.

## Code Conventions

- Keep files around 500 lines when possible; split one that grows beyond that unless there is a strong reason not to.
- Small, focused commits with imperative messages (e.g., "Add config parsing").
- PR squash merge unless preserving individual commit history.

## CI

The Go suite, isolated macOS launchd check and before/after legacy CLI smoke test run on pull requests and main.

## Key Scripts

- `scripts/release.sh <version>` — build multi-platform release artifacts to `dist/`
- `scripts/install-launchd.sh` / `scripts/uninstall-launchd.sh` — manage launchd agent
- `scripts/smoke-launchd.sh` — isolated one-shot job test
- `scripts/upgrade-preservation-smoke.sh` — before/after upgrade validation
- `scripts/init-config.sh <paths...>` — initialize config with backup roots
