# Application recovery

## Scope

The capture adapter expects a workspace with `workspace.sqlite`, `authority.json` and related regular files. Its exporter must support the following invocation on an isolated copy.

```sh
"$exporter" --storage-maintenance backup --data "$staged" --destination "$export"
```

The adapter takes an online SQLite backup including committed log pages and copies regular files into private staging. It compares names, file identities, modes, sizes and modification times across the capture. Detected changes cause up to three attempts. A busy source can miss a run. This check cannot make independent application writes into one transaction. A stopped source is preferable when the application has long multi-file operations.

The native exporter controls exclusions such as fetched mail and rebuildable search indexes. The adapter omits control traffic, temporary files, the search database and database working files. Unsupported links fail capture. The export must include a version 1 `backup-manifest.json` with a complete SHA-256 inventory, database format, operational write count and workspace identity. Baxter checks those fields against the authority record and database, including integrity and foreign keys. Missing entries and unlisted files invalidate the export.

Only the export is covered. Separately account for linked folders, repository edits, provider sessions, preferences outside the data directory, credentials and device identities. Never assume an external path in a recovered record points to the intended files. Temporary plaintext is private and removed on normal exit. Check for interrupted job directories after a crash.

## Configure storage

Copy the example TOML outside the checkout with permission 0600. Set absolute paths to the data root and trusted application executable. Do not use a wrapper that starts the normal host. For a rehearsal remove the entire S3 section and set `application.local_repository` to a new absolute directory outside the source. Keep that path stable for the rehearsal.

For S3, use one dedicated bucket prefix per workspace. Only one host may write it. The local job lock does not coordinate machines. Use an AWS profile available to the login user, with list permission scoped to the prefix, object reads and writes, and multipart upload permissions as needed. For unattended access, use a noninteractive profile such as an AWS credential process with an absolute executable path. Test it with an empty shell environment. An interactive SSO session can expire. Use separate recovery access with read and list permissions. Omit delete permission until retention is enabled.

Keep the passphrase in a Keychain generic password item matching the configured service and account. Confirm access without prompts in the login session. Never put secrets in the plist, logs, arguments or TOML. The CLI also accepts `BAXTER_PASSPHRASE` for isolated tests. Run `app preflight` to check source paths and repository access. It cannot prove write access or that future credentials will refresh.

Baxter wraps a random master key with an Argon2id-derived key. It encrypts file contents and manifests using AES-256-GCM. Object names expose content digests and snapshot times. New uploads are read back before publication. A manifest stores paths relative to the export. Save an independent `app key-copy --to NEW_FILE` after the first backup. Keep it separate from the passphrase. Preserve the bucket, region, prefix and access recovery instructions. Losing all copies of the wrapped key makes the ciphertext unrecoverable.

## Operations

Run commands as `baxter -config /absolute/path/application.toml app COMMAND`.

| Command | Behavior |
|---|---|
| `run` | Capture once and publish an incremental snapshot |
| `scheduled` | Capture, perform due maintenance and report success |
| `status` | Print local scheduled-run timestamps and fail on an unfinished or overdue job |
| `list` | List stored snapshot IDs and the latest pointer |
| `verify` | Decrypt and check every referenced file |
| `drill` | Restore into a private temporary directory and revalidate the native export |
| `prune` | Preview expiration and unreferenced object count |
| `prune --apply` | Apply the configured policy after verifying the latest snapshot |

The first scheduled job performs a complete restore drill. Later jobs verify at least every 24 hours when running successfully and repeat the drill after seven days. Logs are under `~/Library/Logs/baxter`. A pending or failed run, a backup older than two hours, verification older than 26 hours or a drill older than eight days makes status fail. To detect a missing host, configure a separate monitoring service to alert on missing hourly check-ins. Store its private HTTPS GET URL in Keychain under service `baxter-heartbeat` and set `application.heartbeat_account`. Only successful scheduled jobs send a check-in. Without that setting no external notification is sent.

The installer registers a per-user agent. It requires a logged-in session and starts a run immediately. Uninstall with `scripts/uninstall-launchd.sh` when idle. Neither script changes the old daemon or deletes backups.

## Expiration

Zero keeps every remote snapshot. A limit of two or more retains the newest N points. To preview, use a separate copy of the config with the proposed count and run `app prune`. Putting a positive limit in the scheduled config also enables automatic expiration after due verification. The plan authenticates stored manifests, checks references and refuses a mixed workspace or changed inventory. It deletes old manifests first and only then data unique to them. Interrupted deletions can leave unused objects. Bucket version history may consume additional storage. Never expire shared data objects by age alone.

## Recover without the original Mac

1. Keep the old host offline. Use a compatible application build, the CLI, read-only S3 access, the passphrase and the original repository settings. Omit source and exporter paths on the replacement. No previous local manifest or salt is necessary.
2. List and select a snapshot. Use `--key-copy FILE` on list, verify, drill or recover if remote recovery metadata is lost. A saved pointer can be outdated. Select a retained ID explicitly.
3. Restore to a new private directory. Use the application's offline recovery report on the export. Confirm recent known work, attachments, identity, format, linked resources and access changes.
4. To stage an inactive workspace, use `--workspace` with a second new destination. The inventory stays beside the workspace. Inspect it with the compatible build before adopting it. Follow the application's recovery review, reauthenticate services and pair devices again. Review pending work before starting any background jobs. Baxter never starts a recovered host or overwrites an existing directory.

```sh
baxter -config "$cfg" app list --key-copy "$kit"
baxter -config "$cfg" app recover --snapshot "$id" --key-copy "$kit" --to "$HOME/RecoveryCheck"
baxter -config "$cfg" app recover --snapshot "$id" --key-copy "$kit" --workspace --to "$HOME/RecoveryCandidate"
```
