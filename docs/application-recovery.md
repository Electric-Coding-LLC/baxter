# Application recovery

## Snapshot command

Set `application.snapshot_command` to an array beginning with an absolute executable path. Any following arguments form a fixed prefix. Latch appends the arguments below literally, without a shell. The command is trusted code with the user's file access. Use a program that can run unattended with a private working directory, temporary HOME and TMPDIR and only a system PATH. Never take the command from an archive.

| Arguments appended by Latch | Application responsibility |
|---|---|
| `snapshot --data SOURCE --destination NEW` | Read the live source safely, choose exclusions, create and validate a self-contained snapshot in a new directory. Fail if consistency cannot be established. |
| `validate-snapshot --data EXPORT` | Check native integrity and identity without modifying the recovered files or opening a live host. Required for drills. |
| `prepare-workspace --data EXPORT --destination NEW` | Optionally create a separate, inactive workspace from a checked export. Required only for `recover --workspace`. |

On success exit zero and write one UTF-8 JSON object to stdout (at most 64 MiB). Report the destination tree, or the input tree for validation. Include every regular file, including any native metadata. For example, this describes a single empty file.

```json
{"version":1,"applicationID":"stable-store-42","files":[{"path":"notes/empty.txt","length":0,"digest":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}]}
```

Use the same nonblank applicationID for every snapshot of one data set. Paths must be unique, relative and slash-separated without dot components. Length is in bytes. Digest is lowercase SHA-256. Latch compares the entire tree to this list and rejects links, special files, missing or extra files and empty inventories. Empty directories and file permissions are not preserved. Include any necessary recovery metadata in the files themselves. The JSON reply travels over stdout only. Exit nonzero on failure. Latch omits child output from logs.

## Upgrading an existing job

Keep the current job in place until the application implements these operations. Rehearse with a disposable repository first. Replace `exporter` with `snapshot_command` in a separate config. Keep the original repository, passphrase and exact application ID. Run a drill against an older snapshot before switching the scheduled job. Existing encrypted manifests and recovery keys need no conversion. Latch refuses the legacy setting to prevent launching an incompatible application against live data.

Only the export is covered. Separately account for linked folders, repository edits, provider sessions, preferences outside the data directory, credentials and device identities. Never assume an external path in a recovered record points to the intended files. Temporary plaintext is private and removed on normal exit. Check for interrupted job directories after a crash.

## Configure storage

Copy the example TOML outside the checkout with permission 0600. Set absolute paths to the data root and trusted application executable. Do not use a wrapper that starts the normal host. For a rehearsal remove the entire S3 section and set `application.local_repository` to a new absolute directory outside the source. Keep that path stable for the rehearsal.

For S3, use one dedicated bucket prefix per workspace. Only one host may write it. The local job lock does not coordinate machines. Use an AWS profile available to the login user, with list permission scoped to the prefix, object reads and writes, and multipart upload permissions as needed. For unattended access, use a noninteractive profile such as an AWS credential process with an absolute executable path. Test it with an empty shell environment. An interactive SSO session can expire. Use separate recovery access with read and list permissions. Omit delete permission until retention is enabled.

Keep the passphrase in a Keychain generic password item matching the configured service and account. Confirm access without prompts in the login session. Never put secrets in the plist, logs, arguments or TOML. The CLI also accepts `LATCH_PASSPHRASE` for isolated tests. Run `app preflight` to check source paths and repository access. It cannot prove write access or that future credentials will refresh.

Latch wraps a random master key with an Argon2id-derived key. It encrypts file contents and manifests using AES-256-GCM. Object names expose content digests and snapshot times. New uploads are read back before publication. A manifest stores paths relative to the export. Save an independent `app key-copy --to NEW_FILE` after the first backup. Keep it separate from the passphrase. Preserve the bucket, region, prefix and access recovery instructions. Losing all copies of the wrapped key makes the ciphertext unrecoverable.

## Operations

Run commands as `latch -config /absolute/path/application.toml app COMMAND`.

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

The first scheduled job performs a complete restore drill. Later jobs verify at least every 24 hours when running successfully and repeat the drill after seven days. Logs are under `~/Library/Logs/latch`. A pending or failed run, a backup older than two hours, verification older than 26 hours or a drill older than eight days makes status fail. To detect a missing host, configure a separate monitoring service to alert on missing hourly check-ins. Store its private HTTPS GET URL in Keychain under the service specified in `application.heartbeat_service` (`latch-heartbeat` in the example, `baxter-heartbeat` if omitted) and set `application.heartbeat_account`. Only successful scheduled jobs send a check-in. Without that setting no external notification is sent.

The installer registers a per-user agent. It requires a logged-in session and starts a run immediately. Uninstall with `scripts/uninstall-launchd.sh` when idle. Neither script changes the old daemon or deletes backups.

## Expiration

Zero keeps every remote snapshot. A limit of two or more retains the newest N points. To preview, use a separate copy of the config with the proposed count and run `app prune`. Putting a positive limit in the scheduled config also enables automatic expiration after due verification. The plan authenticates stored manifests, checks references and refuses a mixed workspace or changed inventory. It deletes old manifests first and only then data unique to them. Interrupted deletions can leave unused objects. Bucket version history may consume additional storage. Never expire shared data objects by age alone.

## Recover without the original Mac

1. Keep the old host offline. Use a compatible application build, the CLI, read-only S3 access, the passphrase and the original repository settings. Omit the source path. Keep the trusted snapshot command for application validation. If the application is unavailable, omit the command and use plain `recover` for a byte-verified export only (`application_validated=false`). No previous local manifest or salt is necessary.
2. List and select a snapshot. Use `--key-copy FILE` on list, verify, drill or recover if remote recovery metadata is lost. A saved pointer can be outdated. Select a retained ID explicitly.
3. Restore to a new private directory. Use the application's offline recovery report on the export. Confirm recent known work, attachments, identity, format, linked resources and access changes.
4. To stage an inactive workspace, use `--workspace` with a second new destination. The original export remains alongside the workspace. Inspect it with the compatible build before adopting it. Follow the application's recovery review, reauthenticate services and pair devices again. Review pending work before starting any background jobs. Latch never starts a recovered host or overwrites an existing directory.

```sh
latch -config "$cfg" app list --key-copy "$kit"
latch -config "$cfg" app recover --snapshot "$id" --key-copy "$kit" --to "$HOME/RecoveryCheck"
latch -config "$cfg" app recover --snapshot "$id" --key-copy "$kit" --workspace --to "$HOME/RecoveryCandidate"
```
