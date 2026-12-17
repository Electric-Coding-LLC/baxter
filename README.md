# Baxter

Baxter protects local application data with encrypted, incremental backups to S3. A Go CLI runs once and exits. A macOS LaunchAgent starts it at login and hourly while the user is logged in.

Each application creates and validates its own snapshots. Baxter checks the complete file inventory, encrypts the files and manages retention and recovery. The [recovery guide](docs/application-recovery.md) describes the format, unattended access, monitoring and replacement-host recovery. Use [application.example.toml](application.example.toml) as a starting point.

## Before enabling a schedule

1. Build with `go build -o ./baxter ./cmd/baxter` or verify the CLI from a release. Set `application.snapshot_command` to a compatible exporter. Migrate the old `exporter` setting before upgrading a scheduled job.
2. Choose a dedicated S3 prefix with one writer. Configure the AWS profile and Keychain item. Keep the private config outside the repository.
3. Run the commands below with a disposable workspace first. Keep the recovery file, passphrase and independent access to the bucket available after the loss of the host.
4. After a successful restore drill, install the agent using a stable absolute binary path. Review the deletion policy separately. The example disables deletion.

```sh
cfg="$HOME/Library/Application Support/baxter/application.toml"
./baxter -config "$cfg" app preflight
./baxter -config "$cfg" app run
./baxter -config "$cfg" app key-copy --to "/Volumes/RecoveryKit/application-key.json"
./baxter -config "$cfg" app drill
./scripts/install-launchd.sh "$PWD/baxter" "$cfg"
./baxter -config "$cfg" app status
```

## Existing installations

This version retires the menu bar app, background daemon and HTTP interface. Building it leaves installed copies alone. Keep the old binary and configuration until recovery has been rehearsed. Quit the old app and stop its old job before switching schedules. The new installer manages only the new job.

[Legacy file commands](docs/file-backups.md) remain available with the original file configuration. Each application repository has a separate identity, key and retention policy. Never point the new job at an existing file prefix.

## Development

Use synthetic data. Run `go test ./...`, `go test -race ./...`, `go vet ./...`, `govulncheck ./...` and on macOS `./scripts/smoke-launchd.sh`. See the [release playbook](docs/release-playbook.md).
