package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

type versionEntry struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	ID       string `json:"id,omitempty"`
}

const versionListLimit = 2_000_000

var errVersionListLarge = errors.New("Version history is too large to list. Inspect the archive directly.")

func versionRoot(s *workerState, j *mapping, side string) (string, error) {
	root, dir, err := openVersionRoot(s, j, side)
	if dir != nil {
		dir.Close()
	}
	return root, err
}

// Keep the local root pinned for enumeration. A missing archive isn't an
// error: transfers create these directories only when replacing a file.
func openVersionRoot(s *workerState, j *mapping, side string) (string, *os.File, error) {
	if !safeComponent(j.ID) || !safeVersionPath(j.ID) || strings.ContainsAny(j.ID, `*?[]{}`) {
		return "", nil, errors.New("Invalid version archive identity.")
	}
	switch side {
	case "remote":
		prefix, err := require(j.Account)
		if err != nil {
			return "", nil, err
		}
		return prefix + versionArchive + "/" + j.ID, nil, nil
	case "local":
		root := filepath.Join(s.dir, "versions", j.ID)
		dir, err := openRestoreDir(root)
		if errors.Is(err, os.ErrNotExist) {
			return root, nil, nil
		}
		if err != nil {
			return "", nil, err
		}
		return root, dir, nil
	default:
		return "", nil, errors.New("Choose a local or remote version archive.")
	}
}

func versionStamp(name string) bool {
	stamp, suffix, ok := strings.Cut(name, "-")
	if !ok || len(stamp) != 16 || len(suffix) != 8 || suffix != strings.ToLower(suffix) {
		return false
	}
	_, dateErr := time.Parse("20060102T150405Z", stamp)
	_, hexErr := hex.DecodeString(suffix)
	return dateErr == nil && hexErr == nil
}

func safeVersionPath(path string) bool {
	return validRemotePath(path) && utf8.ValidString(path) && !strings.Contains(path, `\`) && strings.IndexFunc(path, unicode.IsControl) == -1
}

func listVersions(s *workerState, j *mapping, side string) ([]versionEntry, error) {
	root, dir, err := openVersionRoot(s, j, side)
	if err != nil {
		return nil, err
	}
	entries := []versionEntry{}
	if side == "remote" {
		entries, err = listRemoteVersions(root)
	} else if dir != nil {
		defer dir.Close()
		entries, err = listLocalVersions(dir)
	}
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b versionEntry) int {
		left, _, _ := strings.Cut(a.Path, "/")
		right, _, _ := strings.Cut(b.Path, "/")
		if left != right {
			return strings.Compare(right, left)
		}
		return strings.Compare(a.Path, b.Path)
	})
	return entries, nil
}

func listLocalVersions(root *os.File) ([]versionEntry, error) {
	entries := []versionEntry{}
	// Bound work even in trees of ignored entries, and charge the full
	// relative path plus a metadata allowance for each eligible entry.
	remaining, budget := 10_000, versionListLimit
	var walk func(*os.File, string) error
	walk = func(dir *os.File, prefix string) error {
		pinned := fmt.Sprintf("/proc/self/fd/%d/", dir.Fd())
		for {
			names, err := dir.Readdirnames(128)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			remaining -= len(names)
			if remaining < 0 {
				return errVersionListLarge
			}
			for _, name := range names {
				if !safeVersionPath(name) || prefix == "" && !versionStamp(name) {
					continue
				}
				path := prefix + name
				budget -= len(path) + 128
				if budget < 0 {
					return errVersionListLarge
				}
				info, err := os.Lstat(pinned + name)
				if err != nil {
					return err
				}
				if info.IsDir() {
					child, err := os.OpenFile(pinned+name, syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
					if err != nil {
						return err
					}
					err = walk(child, path+"/")
					child.Close()
					if err != nil {
						return err
					}
				} else if prefix != "" && info.Mode().IsRegular() {
					id := fileIdentity(info)
					entries = append(entries, versionEntry{
						Path: path, Size: info.Size(), Modified: info.ModTime().UTC().Format(time.RFC3339Nano),
						ID: fmt.Sprintf("%d:%d", id[0], id[1]),
					})
				}
			}
		}
	}
	err := walk(root, "")
	return entries, err
}

// Re-list from the account root so duplicate paths and changed parent
// directories get the same checks as the original review.
func recheckRemoteVersion(root string, entry versionEntry) error {
	current, err := listRemoteVersions(root)
	if err != nil {
		return err
	}
	if !slices.Contains(current, entry) {
		return errVersionChanged
	}
	return nil
}

func listRemoteVersions(root string) ([]versionEntry, error) {
	account, archive, _ := strings.Cut(root, ":")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Starting lsjson at the archive itself can follow a symlink or select
	// one of several same-named directories. Include the parents in the scan.
	cmd := exec.CommandContext(ctx, "rclone", "lsjson", account+":", "--recursive", "--no-mimetype",
		"--include=/"+archive+"/????????T??????Z-????????/**", "--copy-links=false", "--links=false", "--local-links=false",
		"--drive-skip-shortcuts", "--sftp-skip-links", "--retries", "1", "--low-level-retries", "2")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out, err := io.ReadAll(io.LimitReader(pipe, versionListLimit+1))
	pipe.Close()
	waitErr := cmd.Wait()
	if len(out) > versionListLimit {
		return nil, errVersionListLarge
	}
	if err != nil || waitErr != nil {
		return nil, errors.New("Cannot list remote version history. Check connectivity and permissions.")
	}
	return remoteVersionEntries(out, archive)
}

func remoteVersionEntries(out []byte, archive string) ([]versionEntry, error) {
	var rows []struct {
		Path    string
		ID      string
		Size    *int64
		IsDir   *bool
		ModTime *time.Time
	}
	invalid := errors.New("Invalid remote version listing.")
	if !utf8.Valid(out) || json.Unmarshal(out, &rows) != nil || rows == nil {
		return nil, invalid
	}
	entries := []versionEntry{}
	seen := make(map[string]bool)
	for _, row := range rows {
		if row.Path == "" || row.IsDir == nil {
			return nil, invalid
		}
		if seen[row.Path] {
			return nil, errors.New("Duplicate paths in remote version history. Resolve them in the archive first.")
		}
		seen[row.Path] = true
		path, ok := strings.CutPrefix(row.Path, archive+"/")
		stamp, _, nested := strings.Cut(path, "/")
		if !ok || *row.IsDir || !nested || !versionStamp(stamp) || !safeVersionPath(path) {
			continue
		}
		// Preserve rclone's -1 sentinel for objects of unknown size.
		if row.Size == nil || *row.Size < -1 || row.ModTime == nil {
			return nil, invalid
		}
		entries = append(entries, versionEntry{
			Path: path, Size: *row.Size, Modified: row.ModTime.UTC().Format(time.RFC3339Nano), ID: row.ID,
		})
	}
	return entries, nil
}
