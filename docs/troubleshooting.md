# Troubleshooting

[Omarchy Drive](../README.md) · [Installation](installation.md) · [Sync and transfers](synchronization.md) · [Mounts](mounting.md)

## Run local diagnostics

From a trusted checkout or extracted release on your Omarchy desktop, run:

```sh
./install.sh --doctor
```

Unlike `--check`, this is a local health report, not an installation preflight. It checks prerequisites without reading your rclone configuration or contacting cloud accounts. With Drive installed, it checks whether Omarchy lists the widget and has it enabled on the bar. It also compares the plugin assets and user units with this checkout and asks the installed worker to inspect saved state, preferences, mount records and writable session markers. Scheduled folders require an active, enabled timer. The report uses fixed messages rather than printing raw errors, paths, folder names, accounts or tokens. Review it before sharing.

- **FAIL** (exit 1): investigate before proceeding. For interrupted transfers, review Activity. For a detached writable session, preserve the cache and follow [writable recovery](mounting.md#cache-and-interrupted-writes).
- **WARN** (exit 0 if there are no failures): for example, Drive is busy, optional FUSE support is missing or the installed assets differ from this checkout. If busy, run again when idle. Before the first install, only prerequisites are checked.

The command does not build, repair, start a transfer, mount anything or change your timer. Use a trusted installation: diagnostics execute the installed worker. A source checkout cannot authenticate its binary. The Linux bundle compares the installed worker with its embedded checksum and skips worker checks on mismatch. Use the matching verified bundle, not a different release. Older workers without diagnostic support cannot report local state. A clean report does not verify credentials, remote connectivity, upload completion or file contents. Check **Mounts** for live upload status.

## Installation fails or the widget is missing

Run `./install.sh --check` from the extracted release as your normal desktop user. Check the [required packages](installation.md#requirements), then run `rclone listremotes` locally to confirm that rclone can see your accounts. Do not post that output publicly.

`--doctor` reports an intentionally disabled widget as a warning. To put it back, run `omarchy bar put community.omarchy-drive --section right`. A missing registration or an unavailable shell registry is a failure. Run `omarchy plugin list` from your desktop session. Registration confirms placement, not that every dialog renders correctly.

If an update failed, check the [rollback and recovery instructions](installation.md#if-installation-fails) before retrying. If installation completed but the shell did not register Drive, restart the shell with `omarchy restart shell`. If Drive is still missing, run `omarchy bar put community.omarchy-drive --section right`. Do not install a second copy under another plugin ID.

If Drive reports an active transfer, wait for it to finish. Do not remove a lock file or edit `state.json` to bypass an installation check.

## A stopped transfer still appears to be running

After a crash, reopen the dashboard. If Drive can take the transfer lock and finds an unfinished record, choose **Transfer interrupted → Review…**. Confirm **Mark interrupted** only after checking that the original transfer has stopped. This does not start, resume or undo a transfer. Affected mappings pause for review. Check **Activity** and compare both folders before retrying; one-time transfers skip existing files. Older transfers may have no individual log.

A scheduled check or a **Sync now** batch that encounters an interruption records it instead of starting transfers. Other actions, such as switching accounts, do not clear the record. If Drive is still busy or the record changed while you were reviewing it, reopen the dashboard after the worker exits. If Drive cannot identify the affected mapping, preserve the state directory and logs and seek help. For pending mount uploads, use **Mounts → Recover…** instead.

## A scheduled folder is not updating

**Cannot confirm the shared sync timer is enabled and active:** Drive will not restart existing schedules just to add a new one. Run `./install.sh --doctor` and review schedules across all accounts, including paused folders. Follow the [reinstallation guidance](installation.md#uninstall) before starting the timer, or choose Manual to leave it off.

If changing a schedule fails, check the saved mode and schedule before retrying. A failed timer command leaves the previous mapping in place and does not start the reviewed transfer. The user manager may have applied part of the timer change. Run `./install.sh --doctor` and check the timer before assuming the old schedule is still running.

1. Open the folder in Drive. Check the schedule, the last successful transfer and whether the mapping is paused. **Waiting for files** is normal for a new empty Two-way mapping.
2. Check **Mounts**. A writable session or pending recovery holds transfers for that account. Finish uploads and unmount before expecting sync to resume.
3. If you have scheduled folders, run `systemctl --user status omarchy-drive.timer` locally. The timer checks for due work; a successful check does not prove a transfer occurred. A manual-only setup does not need an active timer.
4. Check **Activity** for a failure. Fix the cause, then [preview a retry](synchronization.md#retry-a-failed-mapping). After a successful retry, resume the mapping separately.

If Two-way reports missing listings or unexpected deletions, preserve both copies and compare them before deciding which changes to keep. Do not force a resync or restore stale listings.

## Mounting or unmounting fails

- **Mount unavailable:** Check `fusermount3`, access to `/dev/fuse` and the [mount folder requirements](mounting.md#mount-an-account-read-only). Never empty an unfamiliar folder to make a mount succeed.
- **Write access unavailable:** Check `rclone version` and pause scheduled Backup mappings for this account. Compare local and cloud copies before resuming Backup.
- **Busy or pending uploads:** Close editors, file managers and terminals using the folder. Choose **Refresh**. Check connectivity and free disk space. Wait for both upload counters to reach zero and retry **Unmount**. Never force-detach the mount.
- **Recover… appears:** Read the [cache recovery instructions](mounting.md#cache-and-interrupted-writes) first. Confirm only on the original account. Preserve the entire cache if its contents or configuration cannot be verified.

## Report a problem

For a reproducible, non-sensitive bug, [choose the bug report form](https://github.com/wayneoco/omarchy-drive/issues/new/choose). Include the Drive and rclone versions from **About**, your Omarchy version, the operation, what you expected and what happened. If possible, reproduce with disposable files.

**Remove private details first.** Do not share credentials, rclone configuration, account names, paths, filenames, raw logs, state or cache directories. Check screenshots for personal information. [Report security-sensitive problems privately](../SECURITY.md).
