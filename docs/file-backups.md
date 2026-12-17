# Legacy file repositories

Keep these separate from application repositories. Use an explicit config and the original prefix.

## Config
- Default path: `~/Library/Application Support/baxter/config.toml`
- Example: `config.example.toml`
- Initialize config with your real backup roots:
- `./scripts/init-config.sh "/Users/<you>/Documents" "/Users/<you>/Pictures"`
- Replacing an existing config now requires `--force`; the script creates a timestamped backup before overwriting.
- `backup_roots` entries must be absolute, non-empty paths.
- `exclude_paths` entries are optional absolute paths to skip (files/folders).
- `exclude_globs` entries are optional glob patterns applied to names and absolute paths (for example: `*.tmp`, `.DS_Store`, `node_modules`).
- The CLI accepts old scheduling fields for compatibility. They do not install a job.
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
  - Set either value to `0` to disable that limit.

## Recovery and cleanup

Use a separate S3 prefix for each Mac. Machines sharing a prefix share a single latest snapshot. Keep a separate copy of `system/recovery.json` for each backup set. If that file disappears, recover the original from a saved copy or an earlier object version. The local salt and passphrase alone cannot reconstruct the random master key.

On a new Mac, configure the original storage location and passphrase, then run `baxter recovery bootstrap`. Baxter rebuilds the local cache from encrypted snapshots. Use a separate state directory (`BAXTER_APP_SUPPORT_DIR`) for a different backup set.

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

## Compatibility Note
- Encryption payload format now writes version 3 objects (compression metadata + encrypted payload).
- Decryption supports payload versions 2 and 3.
- Payload version 1 remains unsupported on current `main`.
