# Contributing to Omarchy Drive

For help with an installation, start with [Troubleshooting](docs/troubleshooting.md). Use the [issue forms](https://github.com/wayneoco/omarchy-drive/issues/new/choose) for bugs and feature requests. Report potential vulnerabilities [privately](SECURITY.md).

## Work on a change

1. Fork the repository and create a short-lived branch from the latest `main`.
2. Keep one change per pull request. Include a regression test for a fix and update the relevant [guide](README.md#choose-how-to-work-with-your-files).
3. Use a concise commit subject such as `fix: preserve the selected remote during retry`. Leave release tags and version changes to the maintainer.
4. Open a pull request against `main` and describe what you verified, including anything you couldn't run. Keep your branch up to date for the required checks.

## Build and test

Use a normal Linux user, not root. Start with the [requirements](docs/installation.md#requirements). Local checks also need GNU Make, Bash, a C compiler for Go’s race detector, Ruby, ShellCheck and Qt 6 Quick Test with the QML modules used by the dialogs. For details, see [development and CI](docs/development.md).

```sh
make help
make build   # Produces ./drive, not an installed plugin
make check   # Includes the portable installer suite; no real mount
```

Run individual targets such as `make test-ui` while iterating. `make release-check` adds a source archive test of **committed HEAD**. It does not publish a release. CI also runs security analysis and verifies the minimum Go and rclone versions.

**Use disposable data.** Never run tests against personal cloud accounts or production sync folders. Do not post credentials, remote names, file paths, logs, screenshots containing personal data or local state. Use local rclone aliases in an isolated home. Never disable a transfer guard to make a test pass.

`make test-mount` is separate because it creates real read-only and writable FUSE mounts. Run it only on a supported desktop with FUSE 3 and systemd user services, after unmounting Drive accounts and finishing transfers. It simulates a disconnect against disposable local files. Never reproduce that interruption on a real account.

## Maintainer acceptance before merge

- Confirm the required CI and CodeQL checks pass for the current head, and review any security alerts.
- On Omarchy, run `./tests/install.sh` for installer changes. Check compact and full-size dialogs for UI changes.
- Personally test the exact candidate on the desktop before merging. For a new runtime build, verify the installed worker and plugin match the candidate. For documentation or workflow-only changes, check the rendered pages or commands instead of reinstalling identical files.
- If a commit changes the candidate, repeat the affected checks. Automated tests do not replace hands-on acceptance.
