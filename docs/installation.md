# Install and update Omarchy Drive

[Omarchy Drive](../README.md) · [Troubleshooting](troubleshooting.md) · [Uninstall](#uninstall)

## Requirements

These minimums apply to the supported Google Drive setup. Use current releases, especially for two-way sync. If upgrading from an older Drive installation, update rclone before running the installer. Earlier rclone versions can reject link-control flags or follow symbolic links during remote restore.

| Dependency | Minimum | Tested with | Required feature |
| --- | --- | --- | --- |
| Go (source only) | 1.23 | 1.27.4 | Build the worker locally; not needed for the Linux x86-64 bundle |
| rclone | 1.76.0 | 1.76.0 and 1.76.1 | Remote version recovery with link protections, bisync and writable cache support |
| systemd | 254 | 262.2 | [`systemd-run --expand-environment=no`](https://www.freedesktop.org/software/systemd/man/latest/systemd-run.html) and user timers |

For the desktop dependencies below, the oldest compatible releases have not been established. Use the Omarchy-packaged versions together rather than installing standalone Quickshell or Qt builds.

| Desktop dependency | Tested with | Purpose |
| --- | --- | --- |
| Omarchy | 4.6.3 | Shell plugin API, bar and theme integration |
| Quickshell / Qt | 0.3.2 (Omarchy build `2b4501a`) / 6.12.1 | QML dashboard, Qt Quick Controls and dialogs |
| libnotify | 0.8.9 | `notify-send` for transfer notifications |

The installer checks the applicable packages and minimum versions, `jq`, `flock` and a running systemd user session. Only source installations check for Go.

## Before installation: connect a cloud account

**Drive requires at least one configured rclone remote.** A remote is a name rclone uses for a storage connection. Run `rclone listremotes` to see which connections you already have.

- If your remote is listed (for example, `gdrive:`), skip setup and continue to [Installation](#installation).
- If it’s missing, run `rclone config`, choose **New remote**, select **Google Drive** (`drive`) and follow the sign-in prompts. Run `rclone listremotes` again to confirm the name appears.

Authentication stays with rclone. See [Accounts](#accounts) for switching remotes and how Drive keeps each folder linked to its account.

### Check rclone environment settings

Use file-based remotes. Drive accepts `RCLONE_CONFIG`, `RCLONE_CONFIG_PASS`, `RCLONE_PASSWORD_COMMAND` and `RCLONE_BWLIMIT`. Other nonempty `RCLONE_` overrides can change the selected remote, filters, link handling or deletion behavior. The installer and worker refuse them rather than silently running a different operation. This also applies to settings inherited by the desktop and systemd user manager, not just your terminal.

If Drive refuses an operation, check **variable names only** with `compgen -e | grep '^RCLONE_'` in Bash and `systemctl --user show-environment | cut -d= -f1 | grep '^RCLONE_'` for the user manager. Do not share values. Preserve any needed account configuration and filters before changing the environment. Recheck the selected account and preview affected mappings before resuming paused schedules. Local version recovery and unmounting remain available.

## Installation

The UI is in English. Drive opens its dialogs in the Omarchy shell and uses the shell’s theme, buttons, dropdowns, switches and text fields. No Python, PyGObject or GTK packages are required. Choose **one** of the following installation methods. Both use the same transfer lock, state checks and rollback handling.

### Linux x86-64 bundle

For `uname -m` = `x86_64`, download `omarchy-drive-linux-amd64.tar.gz` and `SHA256SUMS` from the **same** [GitHub release](https://github.com/wayneoco/omarchy-drive/releases/latest) starting with v0.16.0. You do not need Go. Use a fresh directory for each release. Never extract over a previous installation or run an unverified installer.

Before extracting, check the checksum and verify GitHub’s build provenance with a recent authenticated GitHub CLI (`gh`). Use the exact tag you selected, not necessarily the example below:

```sh
tag=v0.16.0
archive=omarchy-drive-linux-amd64.tar.gz
sha256sum "$archive" | cmp - SHA256SUMS &&
  gh attestation verify "$archive" --repo wayneoco/omarchy-drive \
    --signer-workflow wayneoco/omarchy-drive/.github/workflows/release.yml \
    --source-ref "refs/tags/$tag" --deny-self-hosted-runners &&
  tar -xzf "$archive" && cd omarchy-drive-linux-amd64
```

Stop if any step fails. A matching checksum detects corruption, but alone cannot establish who published the file. The attestation checks the repository, workflow and tag before you trust the included scripts. If you cannot verify the bundle, use a trusted source checkout instead. The installer checks the worker digest again before running it and never falls back to a compiler. Keep the extracted folder for diagnostics and removal.

### Source archive or Git checkout

Download and extract GitHub’s **Source code** archive or use a trusted checkout. This path always builds the worker with Go 1.23+ and may download the pinned `golang.org/x/text` module for Unicode folder comparisons. It ignores any existing worker binary. Use it on other architectures supported by your Omarchy installation and Go toolchain; prebuilt releases are tested only on Linux x86-64.

### Run the installer

From the extracted bundle, source directory or checkout, run these commands as your normal user in an Omarchy desktop session, **without sudo**:

```sh
./install.sh --check  # Optional: verify dependencies and remotes without installing
./install.sh
```

If no remotes exist, the interactive installer offers to open `rclone config`. The installer does not install system packages, start transfers or enable new schedules.

It validates and installs `community.omarchy-drive` under `~/.config/omarchy/plugins/`, installs the two user units under `~/.config/systemd/user/`, initializes missing state, reloads systemd and the shell plugins, and adds Drive to the bar. Opening the popup queries storage for the selected account.

Click the Drive icon to open the dashboard. Start with a disposable folder and review the preview before confirming. **Two-way sync can propagate deletions; it is not a substitute for an independent backup.**

**Transfer safety:** Both `./install.sh` and `./install.sh --check` exit without interrupting a busy Drive worker. Wait for it to finish, then retry. The installer checks again before replacing files and holds the worker lock through deployment. It also refuses state marked as interrupted. The lock covers this plugin’s jobs, not unrelated rclone processes.

**Writable recovery:** Installation and removal (including `--check` and unattended removal with `--yes`) stop if Drive finds a detached writable session or cannot verify a cache marker. A successful unmount clears the session token; cached files may remain. The scripts check the markers again under the worker lock without reading your cached edits. Follow [writable recovery](mounting.md#cache-and-interrupted-writes) with your existing installation before continuing. If Drive is missing or the cache cannot be read, preserve the entire cache and seek help. Do not delete or edit `session.json` to bypass the check.

**Updates:** Close open files, check for [pending uploads or interrupted writable mounts](mounting.md#cache-and-interrupted-writes) and unmount all Drive accounts first. Then run `./install.sh` again when transfers are idle. Existing state is preserved and the previous plugin directory is backed up under `~/.local/state/omarchy-drive/`. If the bar still shows the previous UI, run `omarchy restart shell`. The installer refuses conflicting units and older installations under another plugin ID because they would share the same state and timer.

**Downgrading:** Never downgrade with pending writes or an unresolved writable session. Workers before 0.13 do not understand writable mounts. Drive 0.9 reads older mappings and activity. After a transfer writes new mapping fields, 0.8 cannot read that state. Similarly, a stopped mapping in 0.11 can contain a `cancelled` reason older workers do not recognize. A plugin backup alone is not a rollback. Do not delete state or restore stale bisync listings to work around this; use a compatible worker.

### If installation fails

Run `./install.sh --doctor` for a [read-only local health report](troubleshooting.md#run-local-diagnostics). It does not require a configured remote.

`--check` is a preflight, not a trial deployment. During installation the staged worker also reads the saved mappings under the transfer lock. An incompatible state file stops the upgrade before any installed files are replaced.

- **Before systemd accepts the deployment:** Drive prepares the plugin and both user units before replacing files. If a replacement, verification or user-manager reload fails, the installer attempts to restore the previous files under the same lock. A fresh install removes its own replacements, not your state directory. The installer never rolls back mappings, preferences, version archives, cached edits or bisync listings. Drive stages replacements alongside their destinations so it can restore files without copying across filesystems.
- **If rollback is incomplete:** Preserve the reported staging and backup directories. Do not delete files or run a new install over them until you have inspected the failure. After manually restoring the files, or if the files were restored but systemd could not reload, run `systemctl --user daemon-reload` before using Drive.
- **After a successful systemd reload:** The installed files are committed. If bar registration fails, run `omarchy restart shell`, then `omarchy bar put community.omarchy-drive --section right`. Do not restore a stale backup just to fix the bar.

Rollback handles ordinary command failures and caught termination signals. It cannot guarantee automatic recovery from power loss or `SIGKILL`. If interrupted that way, preserve any `.drive-install.*` directories under `~/.config/omarchy/plugins/` and `~/.config/systemd/user/` for inspection.

### Optional Folio action

To [copy a Google Drive link](synchronization.md#copy-a-google-drive-link-in-folio) from the file manager, run `./folio.sh install` after installing Drive 0.19.0 or later. This adds a separate user plugin under `$XDG_DATA_HOME/folio/plugins/omarchy-drive` (normally `~/.local/share/folio/plugins/omarchy-drive`). Press **F5** in Folio. Run `./folio.sh remove` from the same release to remove this action separately. Neither operation changes sync settings.

## Accounts

**Google Drive is the only officially supported provider.** Check `rclone listremotes --long` for the backend type. A Google Drive remote can have any name; its type must be `drive`. Naming another backend `gdrive:` does not make it Google Drive.

Other backends, including iCloud Drive, WebDAV and wrappers such as `crypt`, are experimental and unsupported. **Switch** asks before selecting one. Choose **Back** to keep the current selection or **Use anyway** to continue. The dashboard shows **Experimental** for these accounts, including previously selected ones. **Mounts** labels them **Unsupported** and remains available for unmounting and recovery. Updating does not disable existing schedules. Pause unwanted jobs individually.

Click **Switch** under the dashboard title to choose a configured remote. The widget remembers the selection. New installations prefer Google Drive (`gdrive:` if available), otherwise use **Select remote**. Legacy mappings stay pinned to `gdrive:` even if it is missing.

- Browsing, manual transfers, new mappings and **Sync now** use the selected remote. Switching does not move files or reassign mappings. Scheduled jobs continue on their own remotes. Activity and bar warnings cover all remotes.
- Each mapping saves the remote name and backend type, not credentials. Missing or changed backends pause affected jobs. Never repoint an existing name to a different account of the same type: rclone’s remote list does not identify that change. Use a new name and a fresh mapping. Do not map aliases of the same storage to overlapping folders. Local folders must not overlap even across accounts.
- Backend support for quota, moves, writable directories and bisync varies. Unavailable quota does not prevent browsing. Try a disposable folder and check the preview before relying on a new backend. Make sure rclone sees the same configuration from your desktop and systemd user environment.

## Uninstall

Finish transfers, resolve pending uploads and unmount all Drive accounts. From the same checkout used to install Drive, run as your normal desktop user:

```sh
./uninstall.sh
```

The script asks for confirmation, disables the user timer, removes the widget through Omarchy, removes the matching systemd user units and reloads the user manager. Use `./uninstall.sh --check` to check without making changes or `./uninstall.sh --yes` to skip only the prompt. The script refuses to proceed if Drive is busy, state indicates an interrupted transfer, another installation shares the same state, or the installed units differ from this release.

Your local and remote files, rclone configuration, mappings, logs and version history are **not deleted**. Omarchy may keep a backup of the plugin. Reinstalling does not restart preserved schedules. Drive uses one timer for **all accounts**. Before running `systemctl --user enable --now omarchy-drive.timer`, review every account and set any folders you don't want to run to **Manual** or pause them. Due folders can run on the next check. Run `./install.sh --doctor` to verify the timer afterward.

If saved schedules exist (even paused ones), adding another schedule requires the shared timer to be enabled and active. To leave it off, choose **Manual** for the new folder. If you change every saved schedule to Manual, the next scheduled folder starts the timer normally.
