# Latch

Latch is a Go CLI for encrypted application recovery on macOS. A per-user launch agent runs a single command. The legacy file CLI still reads and writes its own format.

## Checks

Run `./scripts/check.sh` locally on macOS before pushing. Use only the isolated launchd smoke job. For Linux changes also run `./scripts/check.sh --linux` on the committed revision. Report the revision, results, skipped checks and local log path in the handoff.

## Architecture

- `cmd/latch` calls `internal/cli` for application jobs, status and legacy commands.
- `internal/application` runs the trusted snapshot command, verifies the complete file inventory and manages application repositories. Keep application formats, consistency and workspace preparation in the exporter.
- `internal/backup` scans files, deduplicates content and publishes encrypted manifests. Application exports require all entries.
- `internal/crypto`, `internal/recovery`, `internal/recoverycache` and `internal/storage` handle encryption, metadata, legacy cache hydration and local/S3 objects.
- `internal/config` and `internal/state` resolve TOML settings and private job state.

Never use live workspaces, accounts, secrets or real backups in tests. Review failure behavior before any publication or deletion. Use a dedicated repository for each application and keep samples synthetic.

## Code Conventions

- Keep files around 500 lines when possible; split one that grows beyond that unless there is a strong reason not to.
- Small, focused commits with imperative messages (e.g., "Add config parsing").
- PR squash merge unless preserving individual commit history.

## Key Scripts

- `scripts/release.sh <version>` — check and package locally in `dist/`. Use `--tag` only for a requested stable release. See [the release playbook](docs/release-playbook.md).
- `scripts/install-launchd.sh` / `scripts/uninstall-launchd.sh` — manage launchd agent
- `scripts/smoke-launchd.sh` — isolated one-shot job test
- `scripts/upgrade-preservation-smoke.sh` — before/after upgrade validation
- `scripts/init-config.sh <paths...>` — initialize config with backup roots
