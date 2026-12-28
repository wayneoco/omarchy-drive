# Development and releases

[Omarchy Drive](../README.md) · [Troubleshooting](troubleshooting.md)

See the [native plugin lifecycle proposal](native-lifecycle.md) for the planned migration and safety checks. It does not change the supported installation method.

## Repository layout

| Path | Contents |
| --- | --- |
| `cmd/drive/` | Go worker and its Go tests |
| `community.omarchy-drive/` | Plugin manifest, dashboard, dialogs and translations |
| `systemd/` | User service and timer installed by `install.sh` |
| `lib/` | Checks shared by the installer and uninstaller |
| `tests/` | Installer and FUSE integration scripts, Qt fixtures and release tests |
| `docs/` | User guides and screenshots in `images/` |

## Development

From the repository root, run `make help` to see the available targets. `make check` runs local checks on the working tree. `make release-check` also verifies a clean archive of committed `HEAD`; neither target creates a tag or mounts a filesystem. See [Contributing](../CONTRIBUTING.md) for prerequisites and the hands-on checklist.

To run the checks individually and inspect per-function coverage, use the following commands as a normal user:

```sh
go vet ./...
coverage=$(mktemp)
go test -race -count=1 -coverprofile="$coverage" ./...
go tool cover -func="$coverage"
rm "$coverage"
./tests/install.sh --portable
./tests/ui.sh
shellcheck -x install.sh uninstall.sh tests/*.sh lib/*.sh
ruby tests/release.rb
ruby tests/compat-report-test.rb
ruby tests/docs.rb
./tests/archive.sh  # Checks the committed HEAD, not uncommitted files
```

- **Worker:** install rclone so the integration tests run rather than skip. They use temporary local aliases, not cloud accounts. The Go race detector needs a supported platform and C compiler.
- **Mounts:** `./tests/mount.sh --local-alias` is an optional real FUSE test for a desktop with systemd user services, not a CI requirement. It uses a temporary home, configuration and local source. It verifies read-only access, busy and stale unmount rejection, the uninstall guard and recovery after a renamed parent. It also writes a disposable file, tests pending-upload rejection and simulates an external detach to verify recovery and refusal of a repointed alias. Use rclone 1.76+ in the 1.x series. Unmount existing Drive accounts and run without other Drive operations in progress.
- **Installer:** both modes build the real Go worker in a disposable home and simulate desktop changes. The portable mode substitutes Arch package tools and a minimal manifest check. On Omarchy, also run `./tests/install.sh` without `--portable` to use the installed package tools and real plugin validator. Both modes check that upgrades and removal preserve mappings, history and bisync listings.
- **Dialogs:** `tests/ui.sh` uses Qt 6 Quick Test offscreen. Set `QMLTESTRUNNER` to the absolute path of the Qt 6 runner if it is not `/usr/lib/qt6/bin/qmltestrunner`. The tests load the plugin’s QML pages with stand-ins for shell controls and worker responses. They check navigation, review and confirmation behaviour, not exact theme appearance. For visual checks on Omarchy, use `omarchy agent look plugin "$PWD/community.omarchy-drive"` and inspect the dialogs in the shell.

- **Release policy:** `tests/release.rb` runs the Bash steps from `release.yml` with real `jq` and a fake `gh`. It exercises stable, prerelease, malformed and moved tags and verifies that missing or mismatched manifest versions fail without contacting GitHub.
- **Source archives:** `tests/archive.sh` extracts `git archive HEAD` into a temporary directory, checks executable bits and local documentation links, then runs the portable install, upgrade and removal tests there. This catches files that were present locally but missing from the release. It requires Git, tar, Ruby and the portable test dependencies. Links to external sites are not fetched.

When reporting a problem, redact remote names, paths and file names. Do not attach rclone configuration, credentials, unredacted logs or the widget’s state directory.

### Cloud provider qualification

Google Drive (rclone type `drive`) is the only cloud provider in scope for v1.0 acceptance. Local aliases exercise transfer logic, not cloud behavior. Keep other backends usable for existing accounts and recovery, but do not treat passing local tests as provider qualification.

Before v1.0, verify a fresh Omarchy desktop and a disposable Google Drive account with explicit owner approval. Check account selection, upload and skip-existing behavior, download, scheduled sync, deletion safeguards, version recovery with byte comparisons, and read-only and writable mount recovery. Record results without account names or private paths. Never run these checks against personal data.

### Folder identity and deletion limits

`rpc draft` and `rpc state` return the device and inode in `identity` as two decimal strings. Keep them opaque through Qt preview, approval and retry: JavaScript numbers cannot represent every 64-bit integer. The worker decodes the pair before comparing it with the saved mapping and filesystem. The on-disk mapping format still uses numeric values and needs no migration.

The worker integration tests use local aliases to exercise Mirror at 9, 10 and 11 extra files, reviewed Two-way deletions at 9%, 10% and 11% in each direction, and changes after preview. They also check unattended and retry limits, exclusions, archived copies and oversized preview refusal. Run `go test -count=1 ./cmd/drive -run 'Deletion|OversizedPreview|DialogIdentity'` with rclone installed. Never substitute personal folders or accounts.

## CI and releases

Pull requests, release tags and weekly scheduled runs exercise two Linux configurations: **Go 1.23 with rclone 1.76.0** and **stable Go with rclone 1.76.1**. Both jobs verify the rclone archive checksum, build and vet the worker, run race-enabled tests and verify the source archive. The stable job also checks formatting, shell syntax, ShellCheck, plugin metadata, release rules and offscreen dialogs. Coverage is informational, not a release threshold.

The stable job runs Staticcheck (except `ST1005`, because Drive displays complete error sentences) and `govulncheck` for vulnerabilities reachable from the worker. Tool versions are pinned in `ci.yml`. The weekly job also fuzzes remote paths and mapping persistence for 30 seconds each. To reproduce a fuzz run, use `go test ./cmd/drive -run='^$' -fuzz='^FuzzRemotePath$' -fuzztime=30s` or substitute `FuzzMappingRoundTrip`.

CodeQL analyzes Go and GitHub Actions separately on pull requests, pushes to `main` and a weekly schedule. Dependabot checks Go modules and action references weekly. Review each proposed update against the supported Go version; none of these checks automatically merges a change.

### Daily dependency compatibility

[Dependency Compatibility](https://github.com/wayneoco/omarchy-drive/actions/workflows/compatibility.yml) runs daily at 07:37 UTC, or via **Run workflow** on GitHub. Changes to the monitor itself also run the probes on PRs. These checks are separate from required CI. The README badge tracks the workflow on `main`, including setup failures.

| Probe | What it tests |
| --- | --- |
| Latest stable rclone | Verify the Linux release archive against GitHub’s SHA-256 asset digest. Run the race-enabled worker suite with the committed Go dependencies and local aliases. |
| Latest Go modules | Run `go get -u -t ./...` in an extracted copy, not the checkout. Test with stable Go and a pinned rclone. A changed Go minimum produces a warning: passing on stable does not mean the upgrade supports Go 1.23. |
| Rolling Arch Linux | Install current Arch packages in a disposable container. As an unprivileged user, build and test the worker, run offscreen Qt dialog tests, check `qs --version` and verify systemd units. This does not exercise a live Omarchy shell, FUSE or a running timer. |

Only default-branch scheduled or manual runs can report issues. A separate job with issue-writing permission opens or updates one bot report per failing probe, links the run and posts a recovery comment before closing on success. A recurrence reopens the same report. Closing as **not planned** suppresses further updates for that probe. Setup failures and cancellations do not create or resolve reports. No test logs or private files are copied to issues.

Compare a failed probe with pinned CI and reproduce with disposable data before changing dependencies. Investigate unresolved data-integrity failures before releasing. The monitor never commits dependency updates or publishes a release.

### Test distribution locally

On Linux x86-64 run `make test-bundle` to build the standalone archive and test it in a disposable home. To keep the output, use `out=$(mktemp -d)` then `./scripts/bundle.sh "$out"` and `./tests/install.sh --portable "$out"`. Use a clean tree. The package includes a static Go worker, its license notices, plugin, units, installers and guides. The source installer contains an empty digest; only the packager sets it in the distributed copy. The tests reject missing, substituted and wrong-platform workers, and fail if installation or diagnostics call Go. Local builds have no GitHub attestation.

### Publishing a release

Set `community.omarchy-drive/manifest.json` to the numeric `major.minor.patch` version before merging. The release job rejects a mismatched tag. For example, `v0.8.0-rc.1` and `v0.8.0+build.2` both require `0.8.0` in the manifest. To publish the release, check out the merged commit and push a new [SemVer](https://semver.org/) tag, for example:

```sh
git tag -a v0.8.0 -m 'Release 0.8.0'
git push origin v0.8.0
```

The `v` prefix is optional. The release workflow reruns CI on the tagged commit, then publishes a GitHub Release with generated notes, GitHub’s source archives, `omarchy-drive-linux-amd64.tar.gz` and `SHA256SUMS`. Stable Go CI tests the extracted bundle and passes those exact bytes to the publishing job. Only the tag publication job requests attestation and OIDC write permissions. It verifies the checksum, attests both files, rechecks the tag and publishes without checking out or running project code. Verify the published archive using the [installation instructions](installation.md#linux-x86-64-bundle) before announcing a release. Tags such as `v0.8.0-rc.1` produce prereleases. Non-SemVer tags, tag updates and deletions are ignored. The workflow does not choose a version, edit the manifest or create tags.
