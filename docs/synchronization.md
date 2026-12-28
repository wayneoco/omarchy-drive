# Transfer files and sync folders

[Omarchy Drive](../README.md) · [Accounts](installation.md#accounts) · [Version recovery](recovery.md)

## Dashboard

The dashboard shows account storage where supported (including other Google services for Google Drive), remaining space, folder schedules, and sync status. During a transfer, Drive displays bytes, speed, progress and estimated time remaining when rclone reports them. When rclone reports active files, the dashboard shows one filename (without its directory) and a count of additional active files. The filename disappears when the next update reports no active files. Short operations may finish before the first progress update. [Preview an active transfer](images/progress.png).

- **Folder details:** Click a folder to see its last successful transfer and estimated next check. The timer can run later if the machine is asleep or another transfer is running. A check that just waits for files is not a successful transfer. Older mappings may show **Not recorded**. Choose **Open ↗** to open the original local folder in your file manager.
- **Activity:** Filter the last 30 results by account. Select a result for its log and, on failure, suggested next steps. New transfers, including one-time uploads and downloads, have separate logs. Duration, transferred bytes and file counts appear when known. Older entries point to shared logs that may have been overwritten.
- **About:** See the installed Drive and rclone versions, author and license. **Check for updates** makes a manual request to GitHub for the latest stable release. It sends no account or transfer data. Drive does not download or install updates automatically.

Use **Back** or **Alt+Left** to return one step in a multi-step dialog. When entering a new folder name, **Back** returns to the current listing without creating anything. Earlier steps keep their selections while you go back. **Cancel** exits the workflow. In the Drive browser, **Up** goes to the parent directory, not the previous dialog. Going back does not undo folders you already created.

- **Upload** or **Download** copies one file or folder once. **Download** browses the entire selected account, not just synced folders. It doesn’t require a [mount](mounting.md) or change your sync settings. Search within the current Drive folder and double-click a subfolder or click its **›** button to enter it. The listing refreshes in place; Cancel closes the browser even while a folder loads. Select a folder and press Download to copy it. One-time copies skip files rclone finds at the destination. [Stale listings](recovery.md#recover-a-previous-file) can hide existing files. **New folder** asks for a name. **Create** makes a real remote folder immediately.

### Choosing an upload source

Choose a regular file or a folder, not a symbolic link. Drive refuses your whole home directory, hidden top-level locations such as `~/.ssh`, Drive state (including version history and writable caches), and the active rclone configuration. Selecting a parent folder that contains protected configuration or state is also blocked. Drive checks for mounted aliases, rejects folders containing nested mounts and refuses regular files with multiple hard links, including those inside a selected folder. Choose a narrower source instead.

Drive checks the selected file or folder when you choose it and again when the worker starts. For folders, checking the tree for hard links can take time. If it was replaced or changed, select it again. The worker keeps the selected object open during upload so renaming it cannot redirect the transfer to a replacement at the old path.

**A folder upload includes hidden files.** Drive does not scan the contents for secrets or make a frozen copy of the tree. Review the folder first, including hidden files and linked copies of private data. Do not edit files or move folders during upload. These checks apply to one-time Upload, not to synchronization mappings.

## Copy a Google Drive link in Folio

With Omarchy Drive 0.19.0 or later and a version of Folio that supports plugins, run `./folio.sh install` from the extracted release or checkout **after** installing Drive. Run as your desktop user. Press **F5** in Folio, right-click one synced file or a file in a [Drive-managed mount](mounting.md#copy-a-link-from-a-mount) (0.20.0+) and choose **Share → Copy Google Drive Link**. Paste the link where you want to use it.

**This copies a URL, not a new permission.** Drive uses your existing rclone authorization without opening a browser. It never runs `rclone link`, uploads your file or invites anyone. Existing sharing rules still apply: anyone with access may be able to use the link, including the public if the file was already public. Recipients may need to sign in or request access. Some Google links require an additional resource key that this action does not supply.

Use one regular file, not a folder, shortcut or Google-native document. The dashboard selection does not control which account is used.

- **Synced files:** Drive uses the original mapping and its exclusions. It compares the open local file’s size and SHA-256 checksum with the remote listing. It skips Google Drive shortcuts, including same-named shortcuts. Large files can time out.
- **Mounted files:** Drive uses the mount’s account and checks metadata without downloading the file. You don’t need a sync mapping. Close editors and wait for uploads to finish on writable mounts. This check is not a byte comparison.
- Folio can show the action elsewhere, but an unmapped local file is not eligible. Duplicate visible paths, missing checksums, slow connections and interrupted transfers can also prevent copying. Failed checks leave the clipboard unchanged. A link points to the live remote file, not a snapshot.
- Let active transfers finish. Ensure Folio and Drive see the same rclone configuration. Never repoint a remote name to another account.
- The Folio plugin is separate. To remove it, run `./folio.sh remove` from the same release and press **F5**. To replace it, remove the old copy first. The Drive installer and uninstaller leave the Folio entry alone.

## Sync modes and schedules

Choose **Backup** to copy local changes to the cloud, **Download** for the opposite direction, or **Two-way** to merge changes on both sides. Choose manual runs or a 15-minute, hourly or daily schedule. **Mirror** is manual only.

- Add folder: choose a mode, schedule, local directory and remote directory. Review the dry run before confirming. The mode warning stays above the scrolling log, and approval is briefly disabled to prevent accidental double-clicks. The first transfer runs immediately. Remote contents can change between preview and execution.
- Backup and Download update changed files, including overwriting different destination copies. Neither deletes extras. Mirror is manual only and deletes Drive extras (rclone max-delete 10, not a transaction).
- Two-way merges initially, preferring newer files for collisions. Later runs use numbered conflict copies. Scheduled and bulk runs stop before propagating file deletions; individually reviewed runs can propagate them in either direction within rclone’s 10% limit. Use dedicated folders with independent backups. Do not map removable/mounted folders, duplicate Drive names, or use another sync client on the same trees. Rclone skips symlinks by default.
- **Waiting for files**: if neither side of a new two-way mapping has included files, scheduled runs check file counts without starting bisync, creating placeholder files, logging transfers, or sending completion notifications. Manual mappings check when run. The first files on one side start the initial merge; if files appear on both sides before an unattended run, the mapping pauses for **Select folder → Preview & run**. Resume after review. A failed listing is not treated as empty. Once initialised, an empty folder is treated as a possible deletion, never an instruction to reset history.
- Click a folder: preview and run one folder, pause future runs, resume, or remove the mapping without deleting files. Choose **Edit sync** to change the mode or schedule. **Save schedule** does not run a transfer or reset sync history; the timer checks the new interval against the last run. For mode changes review the dry run before choosing **Apply & run**. Switching to Two-way starts a fresh merge, not a comparison with old listings. Mirror is always manual. Paused mappings stay paused after the reviewed run. Paths, remote, exclusions and versioning stay fixed; use a new mapping to change endpoints. **Sync now** runs enabled folders, including manual mappings except mirrors. Pausing does not cancel an active transfer. Busy requests are rejected rather than queued.
- A user timer checks scheduled folders once per minute after setup. Jobs run only while the user service manager runs. Failures pause the mapping; review Activity and retry manually before resuming. If bisync requires a resync, back up both sides and reconcile differences before recreating the mapping. Do not blindly resync.
- Private local state, bisync listings and logs: `~/.local/state/omarchy-drive/`. Drive retires individual run logs as their entries leave Activity. Logs are bounded; the viewer shows the last 24,000 bytes. Shared legacy logs and versioned files are not part of this cleanup. Removing a mapping does not erase historical state. Do not delete state while using the plugin.

**Two-way progress reporting failed:** If Drive cannot save a progress update or write the log, it lets the running Two-way sync finish rather than interrupting bisync. The dashboard may stop updating. Keep Drive running and wait for the result. Drive pauses that folder, skips the remaining jobs in this batch and sends a warning even with **Issues only** selected. Other schedules remain in place.

Activity can show **Complete** for a successful sync with an incomplete log and no totals. Check free disk space, compare both folders and review Activity before resuming. If the final result could not be saved, follow the [interruption instructions](troubleshooting.md) instead. Do not reset the baseline just because progress stopped updating.

[Preview folder details and activity](images/activity.png) · [Preview the browser, protections and transfer windows](images/dialogs.png)

## Retry a failed mapping

Open **Activity**, select the latest failed or stopped run for a paused mapping, and address the problem shown in the log. Choose **Preview retry** for a fresh dry run. Review both locations and the changes, then choose **Retry now** to run the **whole mapping**, not just the last file. This uses the saved remote, mode, exclusions and version settings, even if you switched dashboard accounts. Normal deletion limits still apply.

Drive checks that the mapping and failed attempt still match at preview and execution. If they change, reopen Activity. A successful retry leaves the mapping paused until you choose **Resume**. Older shared logs and removed mappings do not offer retries. For one-time transfers, select the original account and choose both locations again; inspect the destination first because files rclone finds there are skipped.

If a crash leaves a transfer showing as active, reopen the dashboard and follow the [interrupted transfer instructions](troubleshooting.md#a-stopped-transfer-still-appears-to-be-running). Marking an interruption never retries the transfer.

## Stop a transfer

During a transfer, open the dashboard and check the remote, folder and mode before confirming. Choose **Keep running** to dismiss the prompt without changing anything. A confirmation only applies to that attempt. Previews, archive recovery and cleanup are not controlled by these buttons.

- **Pause after sync…** (Two-way): Drive lets the current folder finish so rclone can update its bisync listings. It then pauses the mapping and skips the rest of this batch. A successful sync appears as complete in Activity; resume the mapping separately. Interrupting bisync can invalidate its listings, so Drive does not offer an immediate stop for Two-way.

- **Stop…** (Upload, Download, Backup or Mirror): Drive sends one interrupt to its own rclone process and waits for it to exit. **Stopping is not rollback.** Files already copied, replaced or deleted stay changed. Wait for **Stopped** in Activity before retrying. Do not kill rclone or remove its lock files.
- A stopped mapping pauses for review. The rest of this batch is skipped; other mappings keep their schedules. Compare both folders, check Activity, then use **Preview & run**. Resume separately after a successful run. Drive does not force a bisync reset. If rclone requires resync, back up and reconcile both sides first.
- One-time transfers have no schedule. Inspect the destination for incomplete or missing files before retrying; rclone skips names it finds there.

## Transfer preferences

Click the **gear** beside the dashboard connection status. Preferences apply across all accounts. Save when Drive is idle; changes apply to future transfers, not one already running.

- **Upload and download:** Enter whole numbers in KiB/s. For example, set upload to `1024` and download to `0` for a 1 MiB/s upload cap and no Drive download cap. Limits apply to rclone file transfers, including mapped folders, one-time copies and remote recovery. They do not throttle browsing, previews or local recovery. Server-side copies do not pass through your network connection.
- **Desktop notifications:** **All transfers** keeps the previous behavior. **Manual transfers and issues** suppresses successful scheduled runs. **Issues only** also suppresses manual successes and schedule confirmations. Failures and safety alerts remain enabled. These choices do not change Activity history.
- **Restore defaults** resets both fields to zero and selects all notifications. Click **Save** to apply. With both fields zero, Drive leaves rclone bandwidth settings alone. Otherwise Drive supplies both directions to `--bwlimit`, overriding any `RCLONE_BWLIMIT` value for those transfers.

Preferences are stored separately in `~/.local/state/omarchy-drive/preferences.json`. If that file is unreadable or invalid, Drive stops rather than silently ignoring a limit. When idle, move only that file aside to return to defaults, then reopen preferences.

## Folder protections

Use **Synced folders → select a mapping → Protections**. New mappings show the same options before the first preview. Cancel the preview to discard changes. **Apply & run** saves the settings and immediately attempts a transfer. A failed transfer leaves the mapping paused with the new settings. Single file/folder uploads and downloads are unchanged.

- **Exclusions**: one rclone glob per line, case-sensitive by default. Examples: `*.tmp`, `.git/**`, `node_modules/**`, `/.obsidian/workspace*.json`. A leading slash anchors the match to the mapping root. Patterns apply to both sides; excluded files are not cleaned up. Changing two-way exclusions requires a new baseline. The preview and confirmed transfer perform a fresh merge of included files, preferring newer copies. This can bring back previously deleted files. No automatic re-baseline on failure.
- **Deletion review**: all two-way mappings, including existing ones, use `--max-delete 0` on the timer and **Sync now**. A blocked mapping pauses. Inspect **Activity**, then **Select folder → Preview & run**. A reviewed run allows up to 10% deletions, not just the files in the preview. Review promptly: contents can change. Resume separately after success. If the limit is exceeded, restore the missing files from an independent copy and reconcile both sides; do not force a run. Rclone also refuses changes to every file in a tree, including some single-file edits. Mirrors remain manual with a ten-file limit. If more files appear after preview, Mirror can delete up to ten files before it stops. A deletion-limit failure pauses the mapping; compare both folders and check version history before retrying. These safeguards do not prevent overwrites.
- **Version history**: checked by default on new mappings, off until selected for existing ones. When rclone replaces or deletes a destination file it can move the previous copy into a UTC-stamped directory on that same side. Local: `~/.local/state/omarchy-drive/versions/<mapping-id>/`. Remote: `<remote>:Omarchy Drive Versions/<mapping-id>/` (reserved). Protections shows the exact paths. There are no snapshots of unchanged files and no automatic expiry. History is not an independent backup.
