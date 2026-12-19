# Latch

Latch protects local application data with encrypted, incremental backups to S3. A Go CLI runs once and exits. A macOS LaunchAgent starts it at login and hourly while the user is logged in.

Each application creates and validates its own snapshots. Latch checks the complete file inventory, encrypts the files and manages retention and recovery. The [recovery guide](docs/application-recovery.md) describes the format, unattended access, monitoring and replacement-host recovery. Use [application.example.toml](application.example.toml) as a starting point.

## Before enabling a schedule

1. Build with `go build -o ./latch ./cmd/latch` or verify the CLI from a release. Set `application.snapshot_command` to a compatible exporter. Migrate the old `exporter` setting before upgrading a scheduled job.
2. Choose a dedicated S3 prefix with one writer. Configure the AWS profile and Keychain item. Keep the private config outside the repository.
3. Run the commands below with a disposable workspace first. Keep the recovery file, passphrase and independent access to the bucket available after the loss of the host.
4. After a successful restore drill, install the agent using a stable absolute binary path. Review the deletion policy separately. The example disables deletion.

```sh
cfg="$HOME/Library/Application Support/latch/application.toml"
./latch -config "$cfg" app preflight
./latch -config "$cfg" app run
./latch -config "$cfg" app key-copy --to "/Volumes/RecoveryKit/application-key.json"
./latch -config "$cfg" app drill
./scripts/install-launchd.sh "$PWD/latch" "$cfg"
./latch -config "$cfg" app status
```

## Upgrading from Baxter

Use `latch` with the existing configuration file. Keep the same S3 prefix, AWS profile, Keychain items and recovery kit. The new examples are for fresh installations. Omitted storage and Keychain settings retain their Baxter defaults, including `baxter-heartbeat` for monitoring.

Latch reuses the existing `baxter` state directory in place. Fresh installations use `latch`. If both directories exist, set `LATCH_APP_SUPPORT_DIR` to the directory containing the intended history. The CLI accepts the old `BAXTER_` environment variables when their `LATCH_` equivalents are unset.

For an hourly Baxter job, keep the existing config path in `cfg`. After preflight and a restore drill, wait for the current job to finish and switch schedules once.

```sh
LATCH_LAUNCHD_LABEL=com.electriccoding.baxter.recovery ./scripts/uninstall-launchd.sh
./scripts/install-launchd.sh "$PWD/latch" "$cfg"
./latch -config "$cfg" app status
```

## Older installations

This version retires the menu bar app, background daemon and HTTP interface. Building it leaves installed copies alone. Keep the old binary and configuration until recovery has been rehearsed. Quit the old app and stop its old job before switching schedules. The new installer manages only the new job.

[Legacy file commands](docs/file-backups.md) remain available with the original file configuration. Each application repository has a separate identity, key and retention policy. Never point the new job at an existing file prefix.

## Development

Run `./scripts/check.sh` locally on macOS before pushing. Use synthetic data. The [contributing guide](CONTRIBUTING.md) covers setup, Linux checks and upgrade testing. Build [release packages](docs/release-playbook.md) on the Mac. Only an explicit release request pushes a version tag.
