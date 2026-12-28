# Mount a cloud account

[Omarchy Drive](../README.md) · [Requirements](installation.md#requirements) · [Troubleshooting](troubleshooting.md)

## Mount an account read-only

**Mounts** lets you browse a whole remote in your file manager without syncing it first. This optional feature needs Linux FUSE (`fuse3`, `fusermount3`, access to `/dev/fuse`), rclone with mount support and a running systemd user session. Other Drive features do not require FUSE.

1. Open **Drive → Mounts**. Find the configured remote, choose **Mount**, check the path and confirm. The dashboard’s selected account does not change.
2. Choose **Open** or browse `~/Cloud/<remote name>/` in your file manager. Files are read-only. Opening files or generating thumbnails can download data. A mount is not a backup or an offline copy. Use synchronized folders for offline editing.
3. Close files and terminals using the mount, then choose **Unmount** and confirm. Drive leaves the empty folder in place. A busy filesystem is not forcibly detached. **Refresh** checks the mount table, not network connectivity.

[Preview the Mounts dialog](images/mounts.png)

Each mount runs in its own transient systemd user service. It is not enabled at login. It can outlive the dashboard or a desktop logout if your user manager keeps running. Read-only mounts do not use a disk VFS cache. Neither mode shares mount access with other users. Bandwidth preferences apply at mount time; remount to pick up changes. Existing sync jobs keep their own schedules and can change what you see through the read-only view.

- Use a file-based rclone configuration accessible to your user service without interactive prompts. Environment-based backend overrides are not supported. Unmount before changing a remote’s configuration or name. Never point the remote back at the mount folder.
- Use an empty, non-symlink directory owned by you. Drive rejects group- or world-writable mount directories and mount locations overlapping a synced folder. Keep mapped folders, one-time transfers and restore destinations outside Drive mounts. Do not rename or move the mount folder while mounted.
- If a mount fails, check FUSE access and the service journal shown in the error. If you remove a remote from rclone, use **Refresh** to find its existing mount and unmount it. Mount and unmount when transfers are idle. Unmount all Drive accounts before updating or uninstalling the plugin.

## Copy a link from a mount

With Drive 0.20.0+ and the [optional Folio action](synchronization.md#copy-a-google-drive-link-in-folio), right-click one regular file under `~/Cloud/<account>/` and choose **Share → Copy Google Drive Link**. This works on read-only and clean writable Google Drive mounts created in **Mounts**, without a sync mapping. Existing Folio users don’t need to reinstall the action. Copying a link does not grant access.

Drive checks the original mount, account and configuration. It compares the mounted file’s size and modification time with two remote listings and checks that the visible path, object IDs and remote checksum agree. It doesn’t download the file. The mounted filesystem doesn’t expose the Google object ID, so a stale entry and a replacement with identical size and timestamp can be indistinguishable. Verify the destination before sending a link.

To detect changes to the remote root or shared drive, Drive reads the selected Google Drive remote’s configuration in memory at mount startup and during link lookup. Only a fingerprint of the configuration path, redacted settings and storage IDs is added to the transient service description. Drive does not log that configuration or store credentials. This is not proof of the signed-in user’s identity. Never repoint a remote name to another account.

For a writable mount, close editors and wait for **all** uploads on that account to finish. Pending writes, uncertain cache state, moved mounts, shortcuts and ambiguous paths can prevent copying. If a stale listing persists, use the normal safe unmount procedure and mount again. Never clear the cache to get a link.

## Mount with write access

**Mount** stays read-only. Choose **Write…** in **Drive → Mounts** only if you want file-manager edits to change the whole remote. This requires rclone 1.76 or newer in the 1.x series and a private user runtime directory at `/run/user/<uid>`. There is no automatic mounting or recovery at login.

**Edits, renames and deletes affect the cloud directly.** They bypass Drive’s preview, version history and deletion limits. Deletions and renames may take effect immediately. Keep an independent backup. Don’t use another client, another remote pointing at the same storage, or another machine to edit these files concurrently.

1. Pause any scheduled **Backup** mappings for this account first. Review the account and cache settings, then confirm **Mount writable**. Writable access is not remembered as a default.
2. Save and close your files. In **Mounts**, choose **Refresh** for a snapshot of pending uploads, active uploads and cached bytes. A successful save in your editor does **not** mean the cloud has received the file.
3. Wait until both upload counts reach zero, close terminals in the folder, then choose **Unmount**. Drive rechecks the upload queue through a private local socket, refuses a busy or unverifiable mount and checks the cache after the service stops. Never force-detach it or shut down with uploads pending.

While a writable session is open or awaiting recovery, Drive skips that remote’s scheduled jobs and blocks manual transfers and remote recovery operations against it. Other accounts can still sync. After clean unmount, overdue jobs may run on the next timer tick. **Compare local files with cloud edits before resuming Backup** or running a manual Backup or Mirror: an older local file can replace your edit.

### Cache and interrupted writes

On the first writable mount, Drive prepares a private session marker before making the account cache available to rclone. If setup stops before that step finishes, correct the underlying problem (such as low disk space), refresh Mounts and retry **Write…** if the account is available. Drive state and its `write-cache` directory must be on the same mount for this first setup.

If Mounts offers **Recover…**, use that instead. A marker can be active even if the mount never appeared. A cache with a missing or unreadable marker is **not** a fresh start, even if the directory looks empty. Preserve it and seek help. Do not delete, rename or copy staging files into the cache.

A missing mount folder or an external unmount does not mean uploads finished. If installation or removal reports **Writable recovery pending**, use the existing Drive widget to recover the original account, wait for uploads to finish, and unmount normally. Retry `--check` only after recovery. Never clear the cache to make an update pass.

Drive uses rclone’s `writes` cache under `~/.local/state/omarchy-drive/write-cache/`, with a private directory per remote name. The initial cache size target is 5 GiB and the free-space reserve is 2 GiB. Choose 1–1024 GiB for each; Drive remembers the last values for that account. These are eviction targets, not hard quotas. Open files, pending writes and the interval between cache checks can cause temporary overruns. Cached content can remain on disk after unmount and is **not encrypted by Drive**.

- If an upload fails, leave the mount attached, check connectivity and available space, then refresh. Avoid editing or removing the cache. An empty queue does not prove a folder is current or another client has not changed a file.
- If the service exits unexpectedly, **Refresh → Recover…** offers to reopen the original cache and retry pending uploads. An interrupted start may also require this step. Confirm only after checking the original account, backend and configuration. Drive checks the configuration path and a fingerprint of redacted remote settings, not the underlying credentials. Never reuse or repoint a remote name.
- If the original configuration is unavailable or cache metadata is inconsistent, preserve the entire cache and `session.json`. Restore the original configuration or seek help before continuing. Do not edit the marker, delete the cache, downgrade, or run another rclone process against it. Recovery cannot guarantee edits that were never flushed to disk.
