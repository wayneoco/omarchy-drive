package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Retention is an explicit, bounded operation, never part of a scheduled sync.
// Use the archive timestamp, not the often much older file modification time.
func cleanupBatch(entries []versionEntry, days string, now time.Time) ([]versionEntry, error) {
	switch days {
	case "30", "90", "180", "365":
	default:
		return nil, errors.New("Choose a supported cleanup age.")
	}
	n, _ := strconv.Atoi(days)
	cutoff := now.UTC().AddDate(0, 0, -n)
	const maximum = 10
	var batch []versionEntry
	// listVersions returns newest first.
	for i := len(entries) - 1; i >= 0 && len(batch) < maximum; i-- {
		entry := entries[i]
		if entry.Size < 0 {
			continue // Unsupported cloud documents are never cleanup candidates.
		}
		stamp, _, nested := strings.Cut(entry.Path, "/")
		if !nested || !versionStamp(stamp) || !safeVersionPath(entry.Path) {
			return nil, errVersionChanged
		}
		archived, err := time.Parse("20060102T150405Z", strings.SplitN(stamp, "-", 2)[0])
		if err != nil {
			return nil, errVersionChanged
		}
		if archived.Before(cutoff) {
			batch = append(batch, entry)
		}
	}
	if len(batch) == 0 {
		return nil, errors.New("No archived files are older than the selected age.")
	}
	return batch, nil
}

func cleanupVersions(s *workerState, j *mapping, entries []versionEntry, action string, args []string) (any, error) {
	if action == "preview-cleanup" && len(args) != 3 || action == "cleanup" && len(args) != 4 {
		return nil, errVersionChanged
	}
	side, days := args[1], args[2]
	batch, err := cleanupBatch(entries, days, time.Now())
	if err != nil {
		return nil, err
	}
	review, err := reviewVersions(j, side, batch, nil, days)
	if err != nil {
		return nil, err
	}
	var bytes int64
	for _, entry := range batch {
		bytes += entry.Size
	}
	if action == "preview-cleanup" {
		review.Text = fmt.Sprintf("Older than %s days · oldest first (up to 10)\nFiles: %d · %d bytes\n%s", days, len(batch), bytes, review.Text)
		return review, nil
	}
	if review.Fingerprint != args[3] {
		return nil, errVersionChanged
	}
	root, err := versionRoot(s, j, side)
	if err != nil {
		return nil, err
	}
	for i, entry := range batch {
		if err := removeVersion(root, side, entry); err != nil {
			return nil, fmt.Errorf("Cleanup stopped after %d confirmed deletions. Reopen Versions to check the archive. %w", i, err)
		}
	}
	return fmt.Sprintf("Archived files deleted: %d. Synced folders were not changed.", len(batch)), nil
}

func removeVersion(root, side string, entry versionEntry) error {
	if side == "remote" {
		// Earlier deletions may take time. Recheck this object and duplicate
		// paths immediately before each delete, not just at batch approval.
		current, err := listRemoteVersions(root)
		if err != nil {
			return err
		}
		if !slices.Contains(current, entry) {
			return errVersionChanged
		}
		// deletefile takes one literal object. Never purge a directory or apply a wildcard.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "rclone", "deletefile", root+"/"+entry.Path, "--retries", "1", "--low-level-retries", "1", "--drive-skip-shortcuts", "--sftp-skip-links", "--copy-links=false", "--links=false", "--local-links=false")
		if cmd.Run() != nil {
			return errors.New("Remote deletion could not be confirmed.")
		}
		return nil
	}
	path := filepath.Join(root, entry.Path)
	dir, err := openRestoreDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(path)
	info, err := os.Lstat(fmt.Sprintf("/proc/self/fd/%d/%s", dir.Fd(), name))
	if err != nil {
		return err
	}
	if !matchesLocalVersion(info, entry) {
		return errVersionChanged
	}
	return syscall.Unlinkat(int(dir.Fd()), name)
}
