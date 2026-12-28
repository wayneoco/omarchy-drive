# Recover files and manage versions

[Omarchy Drive](../README.md) · [Folder protections](synchronization.md#folder-protections) · [Recover pending uploads](mounting.md#cache-and-interrupted-writes)

## Recover a previous file

**Keep an independent backup.** Version history can only protect destination files rclone detects. If a server hides an existing file, a transfer can overwrite it without saving a version, even after a preview. One-time uploads can also overwrite a file the server reports as missing.

For example, in a local test with `rclone serve webdav`, a file added directly to the server’s storage after a directory listing stayed hidden in the cached listing. Uploading through that server instead, or disabling its directory cache, avoided the issue. This finding is specific to the tested setup, not all WebDAV servers or Google Drive. If another tool writes to the same storage, stop and verify the destination reflects those changes before transferring.

[Preview the version browser](images/versions.png)

1. Open a mapped folder and choose **Versions**. Use **Remote** for files replaced by Backup or Mirror, **Local** for Download, and check both for Two-way. You can still browse earlier versions after turning versioning off or changing modes. The remote belongs to the mapping, not necessarily the selected dashboard account.
2. Filter by file path. Each row shows when Drive archived the file (UTC), not when its contents were last edited. The count and total file sizes cover the selected side, not just search matches. These sizes can differ from billed storage. Cloud documents with unknown sizes are counted as skipped and excluded from recovery and cleanup.
3. Click **Recover**, choose a separate, non-hidden folder inside your home directory outside all mapped folders, then review the source, size and destination. **Restore copy** saves a single file without overwriting existing files, changing the archive or running a sync.
4. Inspect the copy. To put it back into sync, pause the mapping, wait for ongoing transfers to finish, keep a copy of the current file and replace it on the appropriate source side. Review **Preview & run** before resuming. A one-way sync can overwrite changes made only at the destination.

For a remote restore, Drive checks the archive again after downloading, before the copy appears. If the file is missing, its reported size, modification time or object ID changed, or Drive cannot verify the listing, the restore stops. Reopen Versions and preview again. This extra listing can take time. It compares metadata, not file contents: a replacement with identical reported metadata can go undetected. Avoid editing the archive during recovery.

The browser requires an existing mapping. Recover what you need before removing it. Removing a mapping leaves the archive on disk or on the remote, accessible at the paths above. Hidden filenames gain a `recovered-` prefix. The destination must support hard links so Drive can publish a complete copy without replacing a file.

## Clean up old versions

Choose **Local** or **Remote**, select an age (30, 90, 180 or 365 days) and click **Preview cleanup**. Drive lists up to ten of the oldest eligible archived files, based on the UTC archive date. **The search filter does not limit cleanup.** Check every path before choosing **Delete versions**. Repeat to review another batch. There is no background deletion or saved expiry policy.

Only regular files under recognized timestamped archive folders are eligible. For oversized archives, unsupported names or links, inspect the archive directly. Drive checks the mapping and candidate metadata again before acting. Avoid modifying the archive from another device during recovery or cleanup: remote changes and deletions are not atomic. If an operation stops, reopen Versions to check what remains. Deletion may be permanent, and a provider’s trash may continue to use space. Empty directories are left alone.
