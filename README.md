# baxter

A simple, secure macOS backup utility with an S3 backend.

## Goals
- Simple, low-friction backups for personal use.
- Client-side encryption before upload.
- Incremental backups with a local manifest.
- Native macOS experience (menu bar UI + background service).

## Architecture (proposed)
- Service (daemon): schedules backups, scans files, encrypts, compresses, and uploads to S3.
- Menu bar app: shows status, last backup, errors, and lets you trigger/configure backups.
- Storage: S3-compatible backend (AWS S3 or compatible providers).
- New backups use a random master key. Baxter wraps it with an Argon2id key derived from the passphrase and stores the wrapped key and salt in `system/recovery.json`.
- IPC: local HTTP daemon API at `127.0.0.1:41820` for UI status and run triggers.

## Initial Scope (MVP)
- Configure backup roots.
- Run manual backup.
- Scheduled backups (daily/weekly).
- Scheduled integrity verify runs.
- Incremental upload using a local manifest.
- End-to-end encryption.
- Restore a file or folder.

## Defaults
- Minimum macOS: Tahoe 26.2.
- Config format: TOML.
- Config + state: `~/Library/Application Support/baxter`.

## Config
- Default path: `~/Library/Application Support/baxter/config.toml`
- Example: `config.example.toml`
- Initialize config with your real backup roots:
- `./scripts/init-config.sh "/Users/<you>/Documents" "/Users/<you>/Pictures"`
- Replacing an existing config now requires `--force`; the script creates a timestamped backup before overwriting.
- `backup_roots` entries must be absolute, non-empty paths.
- `exclude_paths` entries are optional absolute paths to skip (files/folders).
- `exclude_globs` entries are optional glob patterns applied to names and absolute paths (for example: `*.tmp`, `.DS_Store`, `node_modules`).
- Schedule fields:
- `schedule = "daily"` requires `daily_time` in `HH:MM` (24-hour local time)
- `schedule = "weekly"` requires `weekly_day` (`sunday`..`saturday`) and `weekly_time` in `HH:MM`
- `schedule = "manual"` disables automatic runs
- Verify schedule fields:
- `[verify].schedule = "daily"` requires `[verify].daily_time` in `HH:MM`
- `[verify].schedule = "weekly"` requires `[verify].weekly_day` and `[verify].weekly_time`
- `[verify].schedule = "manual"` disables automatic verify runs
- Verify scope controls:
- `[verify].prefix` restricts verification to matching manifest paths
- `[verify].limit` caps entries checked after filtering (`0` = all)
- `[verify].sample` evenly samples filtered entries before limit (`0` = all)
- Encryption key resolution order:
- `BAXTER_PASSPHRASE` (env override)
- macOS Keychain item from `[encryption]` (`keychain_service` + `keychain_account`)
- KDF salt state:
- `~/Library/Application Support/baxter/kdf_salt.bin` stores a random per-install salt used for passphrase key derivation.
- Storage backend selection:
- `s3.bucket` empty -> local object storage at `~/Library/Application Support/baxter/objects`
- `s3.bucket` set -> S3 object storage (requires `s3.region`)
- Local snapshot retention
  - `retention.manifest_snapshots` limits the number of cached snapshots.
  - `retention.manifest_max_age_days` removes cached snapshots older than the configured age.
  - Set either value to `0` to disable that limit. Saving settings in the app preserves the retention policy.

## Recovery and cleanup

Use a separate S3 prefix for each Mac. Machines sharing a prefix share a single latest snapshot. Keep a separate copy of `system/recovery.json` for each backup set. If that file disappears, recover the original from a saved copy or an earlier object version. The local salt and passphrase alone cannot reconstruct the random master key.

On a new Mac, configure the original storage location and passphrase, then run `baxter recovery bootstrap` or use **Connect Existing Backup**. Baxter rebuilds the local cache from encrypted snapshots. The app checks the passphrase before saving it in Keychain. Use a separate state directory (`BAXTER_APP_SUPPORT_DIR`) for a different backup set.

Run `baxter gc --dry-run` while backups are idle. Cleanup reads every stored snapshot and needs the passphrase for encrypted history. It stops if a snapshot cannot be read. A snapshot that expires locally still protects its files while its encrypted manifest exists in storage. Remote history can therefore grow beyond the local retention limits.

## CLI (current)
- `baxter backup run`: scan configured roots, skip configured excludes, encrypt changed files, and store objects.
- Content already referenced by the previous manifest is not uploaded again, so renaming or moving files does not re-send them, and identical new files are stored once.
- Backups scan live files: files deleted during scanning or before upload are omitted from the new snapshot; older snapshots retain their stored versions. Missing backup roots, unreadable files, and content changes between scan and upload still fail the run.
- `baxter backup status`: show manifest/object counts.
- `baxter snapshot list [--limit n]`: list available manifest snapshots (newest first).
- `baxter gc [--dry-run]` plans local snapshot pruning and removes orphaned Baxter data objects. Preview and execution use the same retention calculation.
- `baxter verify [--snapshot latest|<id>|<RFC3339>] [--prefix path] [--limit n] [--sample n]`: verify object presence, decryption, and checksum integrity.
- `baxter restore-drill [--snapshot latest|<id>|<RFC3339>] [--prefix path] [--sample n] [--limit n]`: restore a sampled set of files into a temporary directory, verify checksums, and print a JSON summary.
- `baxter restore list [--snapshot latest|<id>|<RFC3339>] [--prefix path] [--contains text]`: browse/search restoreable paths from the selected restore point.
- `baxter restore [--dry-run] [--verify-only] [--to dir] [--overwrite] [--snapshot latest|<id>|<RFC3339>] <path>`: restore one path from latest or point-in-time snapshot.
- Restore safety defaults:
- existing targets are not overwritten unless `--overwrite` is set
- `--dry-run` shows source and destination without writing files
- `--verify-only` decrypts and verifies checksum without writing files
- `--to` writes under a destination root instead of the original path (escape/traversal outside destination root is rejected)
- restore verifies decrypted content checksum against the manifest before writing
- Object storage uses local mode or S3 mode based on config.
- Backups now write immutable timestamped manifest snapshots under `~/Library/Application Support/baxter/manifests`.

## Daemon (current)
- `baxterd` runs IPC server on `127.0.0.1:41820` by default.
- `baxterd` rejects non-loopback `--ipc-addr` values unless `--allow-remote-ipc` is set.
- If `--allow-remote-ipc` is enabled, `--ipc-token` (or `BAXTER_IPC_TOKEN`) is required and must be sent as `X-Baxter-Token` on all `/v1/*` requests.
- `--ipc-token` and `BAXTER_IPC_TOKEN` accept comma-separated values to support token rotation windows (for example: `current-token,next-token`).
- Daemon scheduler behavior (from `schedule` in config):
- `manual`: no automatic runs
- `daily`: runs at the same local wall-clock time each day while daemon is running
- `weekly`: runs at the same local weekday/time each week while daemon is running
- Verify scheduler behavior (from `[verify]` config):
- `manual`: no automatic verify runs
- `daily`: verify runs at configured local daily time
- `weekly`: verify runs at configured local weekday/time
- `baxterd --once` runs a single backup pass and exits.
- Run once now example:
- `go run ./cmd/baxterd --once`
- Endpoints:
- `GET /v1/status`
  - includes backup fields (`state`, `last_backup_at`, `next_scheduled_at`, `last_error`)
  - includes backup health fields (`last_failure_at`, `consecutive_failures`, `backup_overdue`, `days_since_last_backup`, `last_backup_skipped_count`, `last_backup_skipped`)
  - skipped files include cloud-only files (for example iCloud Drive files offloaded by Optimize Mac Storage); Baxter does not download them, and keeps the last good backup of any it stored before they were offloaded
  - includes verify fields (`verify_state`, `last_verify_at`, `next_verify_at`, `last_verify_error`, and last verify counters)
- `POST /v1/backup/run`
- `POST /v1/verify/run`
- `GET /v1/snapshots?limit=n`
- `GET /v1/restore/list?snapshot=latest|<id>|<RFC3339>&prefix=&contains=`
- `POST /v1/restore/dry-run` (supports optional `snapshot` field)
- `POST /v1/restore/run`
  - supports `path`, optional `to_dir`, optional `overwrite`, optional `verify_only`, optional `snapshot`
  - restore object read failures classify as:
    - `restore_object_missing` (`404`) when the object no longer exists
    - `restore_storage_transient` (`503`) for retryable/transient storage failures
- All `/v1/*` endpoints enforce `X-Baxter-Token` when an IPC token is configured.
- Restore JSON request bodies are capped at 1 MiB.
- IPC HTTP server applies explicit timeout/header limits (`ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`, `MaxHeaderBytes`) for DoS hardening.
- Error responses use JSON: `{"code":"...", "message":"..."}`.

## Compatibility Note
- Encryption payload format now writes version 3 objects (compression metadata + encrypted payload).
- Decryption supports payload versions 2 and 3.
- Payload version 1 remains unsupported on current `main`.

## Daemon Autostart (macOS)
- Install and start launchd agent:
- `./scripts/install-launchd.sh`
- Optional: enable IPC token auth for launchd-managed daemon by setting `BAXTER_IPC_TOKEN` before install.
- Example: `BAXTER_IPC_TOKEN="current-token,next-token" ./scripts/install-launchd.sh`
- Uninstall launchd agent:
- `./scripts/uninstall-launchd.sh`
- One-command smoke check:
- `./scripts/smoke-launchd-ipc.sh`
- If IPC token auth is enabled, set `BAXTER_IPC_TOKEN` before running the smoke check; the script sends `X-Baxter-Token` using the first comma-separated token.
- Installed paths:
- LaunchAgent plist: `~/Library/LaunchAgents/com.electriccoding.baxterd.plist`
- Daemon binary: `~/Library/Application Support/baxter/bin/baxterd`
- In the macOS app, `Start Daemon` can auto-install these paths when missing (if config exists and local build context is available).
- On app startup, the macOS menu app will auto-start the daemon once when config exists and launchd reports it is not running.
- Logs:
- `~/Library/Logs/baxterd.out.log`
- `~/Library/Logs/baxterd.err.log`

## First Backup Runbook
- Add key to Keychain (example):
- `security add-generic-password -U -a default -s baxter -w "<your-passphrase>"`
- Initialize config with your backup roots:
- `./scripts/init-config.sh "/Users/<you>/Documents" "/Users/<you>/Pictures"`
- Run a manual backup:
- `baxter backup run`
- Check backup status:
- `baxter backup status`
- Optional restore preview:
- `baxter restore --dry-run "/Users/<you>/Documents/example.txt"`
- If restoring to an alternate root and the target already exists, use:
- `baxter restore --to "/tmp/restore" --overwrite "/Users/<you>/Documents/example.txt"`

## Test Coverage Highlights
- `internal/backup`: manifest and change-plan behavior plus shared backup runner tests.
- `internal/cli`: backup+restore passphrase smoke test, restore path containment checks, and overwrite behavior checks.
- `internal/daemon`: `/v1/status` schedule visibility and `/v1/backup/run` state transition integration tests.
- `cmd/baxterd`: process-level `--once` integration test verifying manifest/object outputs.

## Swift Style Workflow
- Scope: only `apps/macos/BaxterApp/**/*.swift` and `apps/macos/BaxterAppTests/**/*.swift`.
- Install required tools:
- `brew bundle --file Brewfile --no-upgrade`
- Upgrade to latest tooling when needed:
- `brew bundle --file Brewfile --upgrade`
- Local checks:
- `./scripts/swift-style.sh lint-check`
- `./scripts/swift-style.sh format-check`
- `./scripts/swift-style.sh format-apply`
- Fast local checks (changed files only):
- `./scripts/swift-style.sh lint-check --changed`
- `./scripts/swift-style.sh format-check --changed`
- `./scripts/swift-style.sh format-apply --changed`
- CI behavior:
- PR CI installs with `--no-upgrade` for stable/faster checks.
- Scheduled workflow `.github/workflows/swift-style-tool-refresh.yml` upgrades tools and auto-opens a PR if formatting diffs appear.

## Release
- Full release/install/upgrade/rollback playbook:
- `docs/release-playbook.md`
- Local versioned build artifacts:
- `./scripts/release.sh v0.1.0`
- Artifacts are written to:
- `dist/v0.1.0/`
- Manual RC build (no tag publish):
- `gh workflow run "Release Candidate" -f version=v0.4.0-rc1`
- Required-check stability proving run (10 consecutive attempts):
- `gh workflow run "Required Checks Stability" -f iterations=10`
- Tag push triggers GitHub Release workflow:
- `git tag v0.1.0 && git push origin v0.1.0`
- RC sign-off checklists:
- `docs/v0.4.0-rc1-validation.md`
- `docs/v0.4-rc-go-no-go-checklist.md`

## Release Smoke Matrix
- CLI backup/restore:
- `go test ./internal/cli -run TestRunBackupAndRestoreNestedPaths -v`
- `go test ./internal/cli -run TestRunBackupAndRestoreEdgeFilenames -v`
- Daemon API + scheduling contract:
- `go test ./internal/daemon -run TestDaemonErrorContract -v`
- `go test ./internal/daemon -run TestReloadConfigEndpointUpdatesNextScheduledAtWithFixedClock -v`
- `go test ./internal/daemon -run TestReloadConfigEndpointUpdatesNextVerifyAtWithFixedClock -v`
- `go test ./internal/daemon -run TestDaemonEndToEndReloadScheduledTriggerAndStatus -v`
- `go test ./internal/daemon -run TestRestoreRunEndpoint -v`
- `go test ./internal/daemon -run TestRunVerifyEndpointSuccessUpdatesStatus -v`
- launchd/IPC runtime smoke:
- `./scripts/smoke-launchd-ipc.sh`
- upgrade-preservation smoke:
- `./scripts/upgrade-preservation-smoke.sh --before /path/to/baxter-before --after /path/to/baxter-after`
- macOS app settings:
- `xcodebuild -project apps/macos/BaxterApp.xcodeproj -scheme BaxterApp -destination 'platform=macOS' test`
- Manual verification checklist:
- Save settings with `daily_time`/`weekly_day`/`weekly_time` from the Settings UI.
- Verify invalid schedule entries show inline validation and cannot be saved.
- Confirm daemon error alerts display server-provided error messages.

## Performance Benchmarks
- Backup upload pipeline compression impact:
- `go test ./internal/backup -bench BenchmarkUploadPipelineCompressionImpact -benchmem`
- Encryption metadata overhead sanity check:
- `go test ./internal/backup -bench BenchmarkEncryptBytesV3MetadataOverhead -benchmem`

## First Week Plan
1. Implement config parsing + validation; design TOML schema.
2. Build file scanner + manifest format (hashing, change detection).
3. Implement encryption + compression pipeline.
4. Add S3 upload/download (multipart upload, retries).
5. Create a basic CLI for manual backup and restore.
6. Wire menu bar UI to daemon and show status.

## Repo Layout
- `cmd/baxter`: CLI entrypoint.
- `cmd/baxterd`: daemon entrypoint.
- `internal/cli`: command handlers.
- `internal/config`: config types and loading.
- `internal/backup`: scan + planning.
- `internal/crypto`: encryption + key handling.
- `internal/state`: app config/state paths.
- `internal/storage`: S3 integration.
- `apps/macos`: menu bar app.

## Status
- Active development; core backup/restore, daemon IPC/scheduling, macOS menu UI, and integration tests are in place.

## License
MIT.
