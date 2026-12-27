# Omarchy Drive

[![CI](https://github.com/wayneoco/omarchy-drive/actions/workflows/ci.yml/badge.svg?event=pull_request)](https://github.com/wayneoco/omarchy-drive/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/wayneoco/omarchy-drive)](https://github.com/wayneoco/omarchy-drive/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Browse cloud files, mount accounts read-only or with explicit write access, transfer folders and schedule backups or two-way sync from the Omarchy bar. This community plugin uses QML and Quickshell for the dashboard and dialogs, a Go worker for sync management, and rclone for file transfers. It is not an official Omarchy or rclone project.

<img src="dashboard.png" width="415" alt="Google Drive dashboard open from the Omarchy bar, showing Mounts, the preferences gear, storage usage, transfer controls and folder sync schedules">

## Requirements

These are the earliest versions with the required features, not a fully tested compatibility matrix. Use current releases, especially for two-way sync.

| Dependency | Minimum | Tested with | Required feature |
| --- | --- | --- | --- |
| Go | 1.23 | 1.27.4 | Build the worker during installation and updates; not needed at runtime |
| rclone | 1.68.0 | 1.76.0 | [`listremotes --json`](https://github.com/rclone/rclone/releases/tag/v1.68.0) and bisync options for conflicts and version history |
| systemd | 254 | 262.2 | [`systemd-run --expand-environment=no`](https://www.freedesktop.org/software/systemd/man/latest/systemd-run.html) and user timers |

For the desktop dependencies below, the oldest compatible releases have not been established. Use the Omarchy-packaged versions together rather than installing standalone Quickshell or Qt builds.

| Desktop dependency | Tested with | Purpose |
| --- | --- | --- |
| Omarchy | 4.6.3 | Shell plugin API, bar and theme integration |
| Quickshell / Qt | 0.3.2 (Omarchy build `2b4501a`) / 6.12.1 | QML dashboard, Qt Quick Controls and dialogs |
| libnotify | 0.8.9 | `notify-send` for transfer notifications |

The installer checks the packages above, the three feature minimums, `jq`, `flock` and a running systemd user session.

## Before installation: connect a cloud account

**Drive requires at least one configured rclone remote.** A remote is a name rclone uses for a storage connection. Run `rclone listremotes` to see which connections you already have.

- If your remote is listed (for example, `gdrive:`), skip setup and continue to [Installation](#installation).
- If it’s missing, run `rclone config`, choose **New remote**, select your storage provider and follow the sign-in prompts. Run `rclone listremotes` again to confirm the name appears.

Authentication stays with rclone. See [Accounts](#accounts) for switching remotes and how Drive keeps each folder linked to its account.

## Installation

The UI is in English. Drive opens its dialogs in the Omarchy shell and uses the shell’s theme, buttons, dropdowns, switches and text fields. The installer builds the worker locally with Go and may download the pinned `golang.org/x/text` module for Unicode folder comparisons. No Python, PyGObject or GTK packages are required by Drive.

Download and extract the source archive from the [latest release](https://github.com/wayneoco/omarchy-drive/releases/latest), or use a Git checkout. From the repository root, run these commands as your normal user in an Omarchy desktop session, **without sudo**:

```sh
./install.sh --check  # Optional: verify dependencies and remotes without installing
./install.sh
```

If no remotes exist, the interactive installer offers to open `rclone config`. The installer does not install system packages, start transfers or enable new schedules.

It validates and installs `community.omarchy-drive` under `~/.config/omarchy/plugins/`, installs the two user units under `~/.config/systemd/user/`, initializes missing state, reloads systemd and the shell plugins, and adds Drive to the bar. Opening the popup queries storage for the selected account.

Click the Drive icon to open the dashboard. Start with a disposable folder and review the preview before confirming. **Two-way sync can propagate deletions; it is not a substitute for an independent backup.**

**Transfer safety:** Both `./install.sh` and `./install.sh --check` exit without interrupting a busy Drive worker. Wait for it to finish, then retry. The installer checks again before replacing files and holds the worker lock through deployment. It also refuses state marked as interrupted. The lock covers this plugin’s jobs, not unrelated rclone processes.

**Updates:** Unmount all Drive accounts first, then run `./install.sh` again when transfers are idle. Existing state is preserved and the previous plugin directory is backed up under `~/.local/state/omarchy-drive/`. If the bar still shows the previous UI, run `omarchy restart shell`. The installer refuses conflicting units and older installations under another plugin ID because they would share the same state and timer.

**Downgrading:** Drive 0.9 reads older mappings and activity. After a transfer writes new mapping fields, 0.8 cannot read that state. Similarly, a stopped mapping in 0.11 can contain a `cancelled` reason older workers do not recognize. A plugin backup alone is not a rollback. Do not delete state or restore stale bisync listings to work around this; use a compatible worker.

## Accounts

Click **Switch** under the dashboard title to choose a configured remote. The widget remembers the selection. New installations prefer Google Drive (`gdrive:` if available), otherwise use **Select remote**. Legacy mappings stay pinned to `gdrive:` even if it is missing.

- Browsing, manual transfers, new mappings and **Sync now** use the selected remote. Switching does not move files or reassign mappings. Scheduled jobs continue on their own remotes. Activity and bar warnings cover all remotes.
- Each mapping saves the remote name and backend type, not credentials. Missing or changed backends pause affected jobs. Never repoint an existing name to a different account of the same type: rclone’s remote list does not identify that change. Use a new name and a fresh mapping. Do not map aliases of the same storage to overlapping folders. Local folders must not overlap even across accounts.
- Backend support for quota, moves, writable directories and bisync varies. Unavailable quota does not prevent browsing. Try a disposable folder and check the preview before relying on a new backend. Make sure rclone sees the same configuration from your desktop and systemd user environment.

## Mount an account read-only

**Mounts** lets you browse a whole remote in your file manager without syncing it first. This optional feature needs Linux FUSE (`fuse3`, `fusermount3`, access to `/dev/fuse`), rclone with mount support and a running systemd user session. Other Drive features do not require FUSE.

1. Open **Drive → Mounts**. Find the configured remote, choose **Mount**, check the path and confirm. The dashboard’s selected account does not change.
2. Choose **Open** or browse `~/Cloud/<remote name>/` in your file manager. Files are read-only. Opening files or generating thumbnails can download data. A mount is not a backup or an offline copy. Use synchronized folders for offline editing.
3. Close files and terminals using the mount, then choose **Unmount** and confirm. Drive leaves the empty folder in place. A busy filesystem is not forcibly detached. **Refresh** checks the mount table, not network connectivity.

[Preview the Mounts dialog](mounts.png)

Each mount runs in its own transient systemd user service. It is not enabled at login. It can outlive the dashboard or a desktop logout if your user manager keeps running. Read-only mounts do not use a disk VFS cache. Neither mode shares mount access with other users. Bandwidth preferences apply at mount time; remount to pick up changes. Existing sync jobs keep their own schedules and can change what you see through the read-only view.

- Use a file-based rclone configuration accessible to your user service without interactive prompts. Environment-based backend overrides are not supported. Unmount before changing a remote’s configuration or name. Never point the remote back at the mount folder.
- Use an empty, non-symlink directory owned by you. Drive rejects group- or world-writable mount directories and mount locations overlapping a synced folder. Keep mapped folders, one-time transfers and restore destinations outside Drive mounts. Do not rename or move the mount folder while mounted.
- If a mount fails, check FUSE access and the service journal shown in the error. If you remove a remote from rclone, use **Refresh** to find its existing mount and unmount it. Mount and unmount when transfers are idle. Unmount all Drive accounts before updating or uninstalling the plugin.

## Mount with write access

**Mount** stays read-only. Choose **Write…** in **Drive → Mounts** only if you want file-manager edits to change the whole remote. This requires rclone 1.76 or newer in the 1.x series and a private user runtime directory at `/run/user/<uid>`. There is no automatic mounting or recovery at login.

**Edits, renames and deletes affect the cloud directly.** They bypass Drive’s preview, version history and deletion limits. Deletions and renames may take effect immediately. Keep an independent backup. Don’t use another client, another remote pointing at the same storage, or another machine to edit these files concurrently.

1. Pause any scheduled **Backup** mappings for this account first. Review the account and cache settings, then confirm **Mount writable**. Writable access is not remembered as a default.
2. Save and close your files. In **Mounts**, choose **Refresh** for a snapshot of pending uploads, active uploads and cached bytes. A successful save in your editor does **not** mean the cloud has received the file.
3. Wait until both upload counts reach zero, close terminals in the folder, then choose **Unmount**. Drive rechecks the upload queue through a private local socket, refuses a busy or unverifiable mount and checks the cache after the service stops. Never force-detach it or shut down with uploads pending.

While a writable session is open or awaiting recovery, Drive skips that remote’s scheduled jobs and blocks manual transfers and remote recovery operations against it. Other accounts can still sync. After clean unmount, overdue jobs may run on the next timer tick. **Compare local files with cloud edits before resuming Backup** or running a manual Backup or Mirror: an older local file can replace your edit.

### Cache and interrupted writes

Drive uses rclone’s `writes` cache under `~/.local/state/omarchy-drive/write-cache/`, with a private directory per remote name. The initial cache size target is 5 GiB and the free-space reserve is 2 GiB. Choose 1–1024 GiB for each; Drive remembers the last values for that account. These are eviction targets, not hard quotas. Open files, pending writes and the interval between cache checks can cause temporary overruns. Cached content can remain on disk after unmount and is **not encrypted by Drive**.

- If an upload fails, leave the mount attached, check connectivity and available space, then refresh. Avoid editing or removing the cache. An empty queue does not prove a folder is current or another client has not changed a file.
- If the service exits unexpectedly, **Refresh → Recover…** offers to reopen the original cache and retry pending uploads. An interrupted start may also require this step. Confirm only after checking the original account, backend and configuration. Drive checks the configuration path and a fingerprint of redacted remote settings, not the underlying credentials. Never reuse or repoint a remote name.
- If the original configuration is unavailable or cache metadata is inconsistent, preserve the entire cache and `session.json`. Restore the original configuration or seek help before continuing. Do not edit the marker, delete the cache, downgrade, or run another rclone process against it. Recovery cannot guarantee edits that were never flushed to disk.

## Dashboard

The dashboard shows account storage where supported (including other Google services for Google Drive), remaining space, folder schedules, and sync status. During a transfer, Drive displays bytes, speed, progress and estimated time remaining when rclone reports them. When rclone reports active files, the dashboard shows one filename (without its directory) and a count of additional active files. The filename disappears when the next update reports no active files. Short operations may finish before the first progress update. [Preview an active transfer](progress.png).

- **Folder details:** Click a folder to see its last successful transfer and estimated next check. The timer can run later if the machine is asleep or another transfer is running. A check that just waits for files is not a successful transfer. Older mappings may show **Not recorded**. Choose **Open ↗** to open the original local folder in your file manager.
- **Activity:** Filter the last 30 results by account. Select a result for its log and, on failure, suggested next steps. New transfers, including one-time uploads and downloads, have separate logs. Duration, transferred bytes and file counts appear when known. Older entries point to shared logs that may have been overwritten.
- **About:** See the installed Drive and rclone versions, author and license. **Check for updates** makes a manual request to GitHub for the latest stable release. It sends no account or transfer data. Drive does not download or install updates automatically.

Use **Back** or **Alt+Left** to return one step in a multi-step dialog. When entering a new folder name, **Back** returns to the current listing without creating anything. Earlier steps keep their selections while you go back. **Cancel** exits the workflow. In the Drive browser, **Up** goes to the parent directory, not the previous dialog. Going back does not undo folders you already created.

- Upload or Browse Drive: choose one file or folder. Search within the current Drive folder and double-click a subfolder or click its **›** button to enter it. The listing refreshes in place; Cancel closes the browser even while a folder loads. Select a folder and press Download to copy it. Existing destination names are skipped, not updated. **New folder** asks for a name. **Create** makes a real remote folder immediately.
- Add folder: choose a mode, schedule, local directory and remote directory. Review the dry run before confirming. The mode warning stays above the scrolling log, and approval is briefly disabled to prevent accidental double-clicks. The first transfer runs immediately. Remote contents can change between preview and execution.
- Backup and Download update changed files, including overwriting different destination copies. Neither deletes extras. Mirror is manual only and deletes Drive extras (rclone max-delete 10, not a transaction).
- Two-way merges initially, preferring newer files for collisions. Later runs use numbered conflict copies. Scheduled and bulk runs stop before propagating file deletions; individually reviewed runs can propagate them in either direction within rclone’s 10% limit. Use dedicated folders with independent backups. Do not map removable/mounted folders, duplicate Drive names, or use another sync client on the same trees. Rclone skips symlinks by default.
- **Waiting for files**: if neither side of a new two-way mapping has included files, scheduled runs check file counts without starting bisync, creating placeholder files, logging transfers, or sending completion notifications. Manual mappings check when run. The first files on one side start the initial merge; if files appear on both sides before an unattended run, the mapping pauses for **Select folder → Preview & run**. Resume after review. A failed listing is not treated as empty. Once initialised, an empty folder is treated as a possible deletion, never an instruction to reset history.
- Click a folder: preview and run one folder, pause future runs, resume, or remove the mapping without deleting files. Choose **Edit sync** to change the mode or schedule. **Save schedule** does not run a transfer or reset sync history; the timer checks the new interval against the last run. For mode changes review the dry run before choosing **Apply & run**. Switching to Two-way starts a fresh merge, not a comparison with old listings. Mirror is always manual. Paused mappings stay paused after the reviewed run. Paths, remote, exclusions and versioning stay fixed; use a new mapping to change endpoints. **Sync now** runs enabled folders, including manual mappings except mirrors. Pausing does not cancel an active transfer. Busy requests are rejected rather than queued.
- A user timer checks scheduled folders once per minute after setup. Jobs run only while the user service manager runs. Failures pause the mapping; review Activity and retry manually before resuming. If bisync requires a resync, back up both sides and reconcile differences before recreating the mapping. Do not blindly resync.
- Private local state, bisync listings and logs: `~/.local/state/omarchy-drive/`. Drive retires individual run logs as their entries leave Activity. Logs are bounded; the viewer shows the last 24,000 bytes. Shared legacy logs and versioned files are not part of this cleanup. Removing a mapping does not erase historical state. Do not delete state while using the plugin.

[Preview folder details and activity](activity.png) · [Preview the browser, protections and transfer windows](dialogs.png)

## Retry a failed mapping

Open **Activity**, select the latest failed or stopped run for a paused mapping, and address the problem shown in the log. Choose **Preview retry** for a fresh dry run. Review both locations and the changes, then choose **Retry now** to run the **whole mapping**, not just the last file. This uses the saved remote, mode, exclusions and version settings, even if you switched dashboard accounts. Normal deletion limits still apply.

Drive checks that the mapping and failed attempt still match at preview and execution. If they change, reopen Activity. A successful retry leaves the mapping paused until you choose **Resume**. Older shared logs and removed mappings do not offer retries. For one-time transfers, select the original account and choose both locations again; inspect the destination first because existing files are skipped.

## Stop a transfer

During a transfer, open the dashboard and check the remote, folder and mode before confirming. Choose **Keep running** to dismiss the prompt without changing anything. A confirmation only applies to that attempt. Previews, archive recovery and cleanup are not controlled by these buttons.

- **Pause after sync…** (Two-way): Drive lets the current folder finish so rclone can update its bisync listings. It then pauses the mapping and skips the rest of this batch. A successful sync appears as complete in Activity; resume the mapping separately. Interrupting bisync can invalidate its listings, so Drive does not offer an immediate stop for Two-way.

- **Stop…** (Upload, Download, Backup or Mirror): Drive sends one interrupt to its own rclone process and waits for it to exit. **Stopping is not rollback.** Files already copied, replaced or deleted stay changed. Wait for **Stopped** in Activity before retrying. Do not kill rclone or remove its lock files.
- A stopped mapping pauses for review. The rest of this batch is skipped; other mappings keep their schedules. Compare both folders, check Activity, then use **Preview & run**. Resume separately after a successful run. Drive does not force a bisync reset. If rclone requires resync, back up and reconcile both sides first.
- One-time transfers have no schedule. Inspect the destination for incomplete or missing files before retrying; existing names are skipped.

## Transfer preferences

Click the **gear** beside the dashboard connection status. Preferences apply across all accounts. Save when Drive is idle; changes apply to future transfers, not one already running.

- **Upload and download:** Enter whole numbers in KiB/s. For example, set upload to `1024` and download to `0` for a 1 MiB/s upload cap and no Drive download cap. Limits apply to rclone file transfers, including mapped folders, one-time copies and remote recovery. They do not throttle browsing, previews or local recovery. Server-side copies do not pass through your network connection.
- **Desktop notifications:** **All transfers** keeps the previous behavior. **Manual transfers and issues** suppresses successful scheduled runs. **Issues only** also suppresses manual successes and schedule confirmations. Failures and safety alerts remain enabled. These choices do not change Activity history.
- **Restore defaults** resets both fields to zero and selects all notifications. Click **Save** to apply. With both fields zero, Drive leaves rclone bandwidth settings alone. Otherwise Drive supplies both directions to `--bwlimit`, overriding any `RCLONE_BWLIMIT` value for those transfers.

Preferences are stored separately in `~/.local/state/omarchy-drive/preferences.json`. If that file is unreadable or invalid, Drive stops rather than silently ignoring a limit. When idle, move only that file aside to return to defaults, then reopen preferences.

## Folder protections

Use **Synced folders → select a mapping → Protections**. New mappings show the same options before the first preview. Cancel the preview to discard changes. **Apply & run** saves the settings and immediately attempts a transfer. A failed transfer leaves the mapping paused with the new settings. Single file/folder uploads and downloads are unchanged.

- **Exclusions**: one rclone glob per line, case-sensitive by default. Examples: `*.tmp`, `.git/**`, `node_modules/**`, `/.obsidian/workspace*.json`. A leading slash anchors the match to the mapping root. Patterns apply to both sides; excluded files are not cleaned up. Changing two-way exclusions requires a new baseline. The preview and confirmed transfer perform a fresh merge of included files, preferring newer copies. This can bring back previously deleted files. No automatic re-baseline on failure.
- **Deletion review**: all two-way mappings, including existing ones, use `--max-delete 0` on the timer and **Sync now**. A blocked mapping pauses. Inspect **Activity**, then **Select folder → Preview & run**. A reviewed run allows up to 10% deletions, not just the files in the preview. Review promptly: contents can change. Resume separately after success. If the limit is exceeded, restore the missing files from an independent copy and reconcile both sides; do not force a run. Rclone also refuses changes to every file in a tree, including some single-file edits. Mirrors remain manual with a ten-file limit. These safeguards do not prevent overwrites.
- **Version history**: checked by default on new mappings, off until selected for existing ones. When rclone replaces or deletes a destination file it can move the previous copy into a UTC-stamped directory on that same side. Local: `~/.local/state/omarchy-drive/versions/<mapping-id>/`. Remote: `<remote>:Omarchy Drive Versions/<mapping-id>/` (reserved). Protections shows the exact paths. There are no snapshots of unchanged files and no automatic expiry. History is not an independent backup.

## Recover a previous file

[Preview the version browser](versions.png)

1. Open a mapped folder and choose **Versions**. Use **Remote** for files replaced by Backup or Mirror, **Local** for Download, and check both for Two-way. You can still browse earlier versions after turning versioning off or changing modes. The remote belongs to the mapping, not necessarily the selected dashboard account.
2. Filter by file path. Each row shows when Drive archived the file (UTC), not when its contents were last edited. The count and total file sizes cover the selected side, not just search matches. These sizes can differ from billed storage. Cloud documents with unknown sizes are counted as skipped and excluded from recovery and cleanup.
3. Click **Recover**, choose a separate, non-hidden folder inside your home directory outside all mapped folders, then review the source, size and destination. **Restore copy** saves a single file without overwriting existing files, changing the archive or running a sync.
4. Inspect the copy. To put it back into sync, pause the mapping, wait for ongoing transfers to finish, keep a copy of the current file and replace it on the appropriate source side. Review **Preview & run** before resuming. A one-way sync can overwrite changes made only at the destination.

The browser requires an existing mapping. Recover what you need before removing it. Removing a mapping leaves the archive on disk or on the remote, accessible at the paths above. Hidden filenames gain a `recovered-` prefix. The destination must support hard links so Drive can publish a complete copy without replacing a file.

## Clean up old versions

Choose **Local** or **Remote**, select an age (30, 90, 180 or 365 days) and click **Preview cleanup**. Drive lists up to ten of the oldest eligible archived files, based on the UTC archive date. **The search filter does not limit cleanup.** Check every path before choosing **Delete versions**. Repeat to review another batch. There is no background deletion or saved expiry policy.

Only regular files under recognized timestamped archive folders are eligible. For oversized archives, unsupported names or links, inspect the archive directly. Drive checks the mapping and candidate metadata again before acting. Avoid modifying the archive from another device during recovery or cleanup: remote changes and deletions are not atomic. If an operation stops, reopen Versions to check what remains. Deletion may be permanent, and a provider’s trash may continue to use space. Empty directories are left alone.

## Development

Run the following from the repository root as a normal user:

```sh
go vet ./...
coverage=$(mktemp)
go test -race -count=1 -coverprofile="$coverage" ./...
go tool cover -func="$coverage"
rm "$coverage"
./test_install.sh --portable
./test_ui.sh
shellcheck -x install.sh uninstall.sh test_*.sh lib/*.sh
ruby tests/release.rb
```

- **Worker:** install rclone so the integration tests run rather than skip. They use temporary local aliases, not cloud accounts. The Go race detector needs a supported platform and C compiler.
- **Mounts:** `./test_mount.sh --local-alias` is an optional real FUSE test for a desktop with systemd user services, not a CI requirement. It uses a temporary home, configuration and local source. It verifies read-only access, busy and stale unmount rejection, the uninstall guard and recovery after a renamed parent. It also writes a disposable file, tests pending-upload rejection and simulates an external detach to verify recovery and refusal of a repointed alias. Run it without other Drive operations in progress.
- **Installer:** both modes build the real Go worker in a disposable home and simulate desktop changes. The portable mode substitutes Arch package tools and a minimal manifest check. On Omarchy, also run `./test_install.sh` without `--portable` to use the installed package tools and real plugin validator. Both modes check that upgrades and removal preserve mappings, history and bisync listings.
- **Dialogs:** `test_ui.sh` uses Qt 6 Quick Test offscreen. Set `QMLTESTRUNNER` to the absolute path of the Qt 6 runner if it is not `/usr/lib/qt6/bin/qmltestrunner`. The tests load the plugin’s QML pages with stand-ins for shell controls and worker responses. They check navigation, review and confirmation behaviour, not exact theme appearance. For visual checks on Omarchy, use `omarchy agent look plugin "$PWD/community.omarchy-drive"` and inspect the dialogs in the shell.

- **Release policy:** the Ruby test uses only the standard library and runs the actual Bash steps from `release.yml` with a fake `gh` command. It checks stable, prerelease, malformed and moved tags without creating a tag or contacting GitHub. Ruby and ShellCheck are development tools, not plugin dependencies.

When reporting a problem, redact remote names, paths and file names. Do not attach rclone configuration, credentials, unredacted logs or the widget’s state directory.

## CI and releases

Opening, reopening or updating a pull request runs CI on the latest patch of **Go 1.23** and on **stable Go**. Both jobs build and vet the worker, run Go tests with race detection and exercise the portable installer suite. The stable job also checks formatting, shell syntax, ShellCheck, plugin metadata, release rules and offscreen dialogs. Its GitHub Actions summary shows overall and per-function Go statement coverage. Coverage is informational, not a release threshold.

Include the intended version in `community.omarchy-drive/manifest.json` before merging. To publish the release, check out the merged commit and push a new [SemVer](https://semver.org/) tag, for example:

```sh
git tag -a v0.8.0 -m 'Release 0.8.0'
git push origin v0.8.0
```

The `v` prefix is optional. The release workflow reruns CI on the tagged commit, then publishes a GitHub Release with generated notes and GitHub’s source archives. Tags such as `v0.8.0-rc.1` produce prereleases. Non-SemVer tags, tag updates and deletions are ignored. The workflow does not choose a version, edit the manifest or create tags.

## Uninstall

From the same checkout used to install Drive, run as your normal desktop user:

```sh
./uninstall.sh
```

The script asks for confirmation, disables the user timer, removes the widget through Omarchy, removes the matching systemd user units and reloads the user manager. Use `./uninstall.sh --check` to check without making changes or `./uninstall.sh --yes` to skip only the prompt. The script refuses to proceed if Drive is busy, state indicates an interrupted transfer, another installation shares the same state, or the installed units differ from this release.

Your local and remote files, rclone configuration, mappings, logs and version history are **not deleted**. Omarchy may keep a backup of the plugin. After reinstalling, review the preserved mappings before resuming existing schedules with `systemctl --user enable --now omarchy-drive.timer`.
