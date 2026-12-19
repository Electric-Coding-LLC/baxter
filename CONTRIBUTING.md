# Contributing

## Branches
- main is always stable.
- Use codex/<topic> for Codex work.
- Use feature/<topic> or fix/<topic> for manual work.

## Commits
- Keep commits small and focused.
- Use imperative commit messages, e.g. "Add config parsing".

## Pull Requests
- Open a PR for non-trivial changes.
- Squash merge unless you want to preserve individual commit history.

## Local checks

Run `./scripts/check.sh` in the delivery checkout on macOS before pushing. Include the checked revision and result in the pull request. Rerun after changes. Checks and [releases](docs/release-playbook.md) run locally. Pushing a tag does not start a build.

Use a logged-in macOS session, Git, Xcode Command Line Tools and the Go version in `go.mod`. The script finds Go on PATH or in `~/.local/share/latch/go/bin`. Go downloads dependencies and the pinned vulnerability scanner, which reads the public Go vulnerability database.

The command checks the working tree. It verifies modules, scans for vulnerabilities, runs vet and the normal and race test suites, builds the Linux amd64 CLI, verifies an upgrade with synthetic data and exercises a temporary launchd job. It stops on failure. Each run prints its log path under `.latch/checks/`. Keep logs local.

The upgrade test builds and executes both versions. Use trusted revisions only. By default it compares against the common ancestor with `origin/main`, falling back to `HEAD^` when already at that ancestor or when the remote is unavailable. Use `./scripts/check.sh --base REVISION` to select a specific earlier release. Fetch missing history before running.

For Linux changes, also run `./scripts/check.sh --linux` after committing. Start a local Docker engine first. This sends only the two committed source trees to the active Docker engine and runs the Go and upgrade checks in the official Go image. Launchd requires the Mac run.
