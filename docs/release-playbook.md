# CLI releases

Build on a Mac from a clean checkout. Follow the [local check prerequisites](../CONTRIBUTING.md#local-checks). The release command runs the checks, including the isolated launchd job and upgrade test. Rehearse a restore with a disposable repository before shipping.

## Build a candidate

Run `./scripts/release.sh vX.Y.Z-rcN` with a new version. Use `./scripts/release.sh vX.Y.Z` for a local stable build. Both package the current commit in `dist/<version>/` and leave Git refs unchanged. Use a candidate version for rehearsals so the stable directory stays available.

The package contains arm64 macOS and amd64 Linux binaries, launch agent scripts, an example config, the source commit in `REVISION` and `SHA256SUMS`. Run `shasum -a 256 -c SHA256SUMS` inside the package to verify it. Keep a copy of the verified package outside the checkout if you need it later. These binaries are unsigned by a Developer ID and are not notarized.

## Tag a requested release

After merging to main, run `./scripts/release.sh vX.Y.Z --tag` with a fresh stable version. This checks that the checkout matches the public main branch except for local project instructions. It builds from the fetched public commit, verifies the package, then pushes only the version tag and verifies its target. It never pushes local branches, uploads binaries, creates a GitHub Release or changes an installation. Existing GitHub releases remain available.

If tagging fails, the verified package stays in place. Compare `REVISION` with `git ls-remote origin refs/heads/main refs/tags/vX.Y.Z` before retrying. Never move an existing tag. If the tag is absent and main still matches the package, move the package aside and rerun the command. If main moved, review the new revision before rebuilding.

## Upgrade and rollback

For an upgrade, wait for the job to finish, unload it with the matching uninstall script, retain the prior binary and replace the CLI at its stable path. Run preflight and a restore drill, then reinstall the schedule. To roll back, stop the job and restore the compatible prior binary and its configuration. Preserve all repository data. A file-only CLI cannot recover application snapshots.
