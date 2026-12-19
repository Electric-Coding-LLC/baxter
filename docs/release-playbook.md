# CLI releases

Run `./scripts/check.sh` locally on macOS before release. See [local checks](../CONTRIBUTING.md#local-checks). Confirm a fresh restore from a disposable repository and compatibility with a previous CLI using `scripts/upgrade-preservation-smoke.sh --before OLD --after NEW`.

Build locally with `./scripts/release.sh vX.Y.Z-rcN` using a new version directory. The Release Candidate workflow builds the same files without publication. A requested release uses a `vX.Y.Z` tag. Verify the Release workflow and the published artifacts.

The package contains Darwin arm64 and Linux amd64 binaries, the launch agent scripts, an example application config and checksums. On download run `shasum -a 256 -c SHA256SUMS` from the artifact directory. Set executable permissions on the selected binary and scripts. These CLI artifacts are not a notarized application bundle.

For an upgrade, wait for the job to finish, unload it with the matching uninstall script, retain the prior binary and replace the CLI at its stable path. Run preflight and a restore drill, then reinstall the schedule. To roll back, stop the job and restore the compatible prior binary and its configuration. Preserve all repository data. A file-only CLI cannot recover application snapshots.
