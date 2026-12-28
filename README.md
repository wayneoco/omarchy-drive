# Omarchy Drive

[![CI](https://github.com/wayneoco/omarchy-drive/actions/workflows/ci.yml/badge.svg?event=pull_request)](https://github.com/wayneoco/omarchy-drive/actions/workflows/ci.yml)
[![Dependency compatibility](https://github.com/wayneoco/omarchy-drive/actions/workflows/compatibility.yml/badge.svg?branch=main)](https://github.com/wayneoco/omarchy-drive/actions/workflows/compatibility.yml)
[![Latest release](docs/images/latest-release.svg)](https://github.com/wayneoco/omarchy-drive/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Browse Google Drive, mount accounts and schedule folder transfers from the Omarchy bar. Omarchy Drive uses your existing rclone connections and keeps each synced folder linked to its original account.

**Google Drive is the only officially supported cloud provider.** Other [rclone backends](docs/installation.md#accounts) remain available but are experimental and unsupported. Existing mappings and schedules are unchanged. Omarchy Drive is an independent project, not affiliated with Google.

<img src="docs/images/dashboard.png" width="415" alt="Google Drive dashboard open from the Omarchy bar, showing Mounts, the preferences gear, storage usage, transfer controls and folder sync schedules">

## Quick start

1. On your Omarchy desktop, check the [requirements](docs/installation.md#requirements). You’ll need rclone 1.76.0+ and systemd 254+. The Linux x86-64 bundle doesn’t require Go. Source installs need Go 1.23+. Mounting is optional and requires FUSE 3.
2. Run `rclone listremotes`. If your Google Drive account isn’t listed, [connect it with `rclone config`](docs/installation.md#before-installation-connect-a-cloud-account).
3. From the [latest release](https://github.com/wayneoco/omarchy-drive/releases/latest), [verify and extract the Linux x86-64 bundle](docs/installation.md#linux-x86-64-bundle) or use the source archive. From the extracted folder, run as your desktop user **without sudo**:

   ```sh
   ./install.sh --check
   ./install.sh
   ```

4. Open Drive from the bar. Start with a disposable folder and review the preview before confirming a transfer.

## Choose how to work with your files

| I want to… | Use |
| --- | --- |
| Copy a Google Drive file link without changing access | [Folio → Share → Copy Google Drive Link](docs/synchronization.md#copy-a-google-drive-link-in-folio) (optional; synced files since 0.19.0, mounted files since 0.20.0) |
| Copy a file or folder once | [Upload or Download](docs/synchronization.md#dashboard) |
| Update a local or cloud copy on a schedule | [Backup, Download or Two-way](docs/synchronization.md#sync-modes-and-schedules) |
| Browse a remote in my file manager without syncing it first | [Mount read-only](docs/mounting.md#mount-an-account-read-only) |
| Edit files directly on a remote | [Write access and pending uploads](docs/mounting.md#mount-with-write-access) — requires rclone 1.76+ in the 1.x series |
| Limit bandwidth or change notifications | [Transfer preferences](docs/synchronization.md#transfer-preferences) |
| Recover an older file or review stored versions | [Version recovery and cleanup](docs/recovery.md) |
| Check installation health without contacting the cloud | [`./install.sh --doctor`](docs/troubleshooting.md#run-local-diagnostics) |
| Resolve a failed transfer or interrupted mount | [Troubleshooting](docs/troubleshooting.md) |

**Keep an independent backup.** Two-way sync can propagate deletions. Mirror can delete destination files. Writable mounts change cloud files directly, bypassing Drive’s previews, version history and deletion limits. [Review folder protections](docs/synchronization.md#folder-protections) before using important data.

## Updates and removal

Finish transfers, [resolve pending writes](docs/mounting.md#cache-and-interrupted-writes) and unmount all Drive accounts first. Run `./install.sh` from a new release to update, or `./uninstall.sh` from the matching checkout to remove the desktop integration. Both preserve your files and mapping state. See [installation, upgrades and removal](docs/installation.md) for details and downgrade precautions.

## Project

This community plugin uses Go, QML, Quickshell and rclone. It is not an official Omarchy or rclone project.

[Contributing](CONTRIBUTING.md) · [Development and tests](docs/development.md) · [Report a bug](docs/troubleshooting.md#report-a-problem) · [Security policy](SECURITY.md) · [MIT license](LICENSE)
