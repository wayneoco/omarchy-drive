package main

import (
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

type restorePlan struct {
	Destination string   `json:"destination"`
	Identity    []uint64 `json:"identity"`
}

// Open each component relative to its pinned parent. O_NOFOLLOW on just the
// last component would still allow an ancestor to redirect the copy.
func openRestoreDir(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("Choose an absolute folder path.")
	}
	dir, err := os.Open("/")
	if err == nil && path == "/" {
		return dir, nil
	}
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		fd, err := syscall.Openat(int(dir.Fd()), part, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		dir.Close()
		if err != nil {
			return nil, fmt.Errorf("Cannot open folder without following links: %w", err)
		}
		dir = os.NewFile(uintptr(fd), part)
	}
	return dir, nil
}

func restoreTarget(s *workerState, entry versionEntry, dir string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(home, dir)
	if err != nil || strings.Contains("/"+rel, "/.") || !utf8.ValidString(dir) || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return "", errors.New("Choose a non-hidden folder inside your home directory.")
	}
	stamp, _, nested := strings.Cut(entry.Path, "/")
	if !nested || !versionStamp(stamp) || !safeVersionPath(entry.Path) || entry.Size < 0 {
		return "", errors.New("Invalid archived file.")
	}
	name := filepath.Base(entry.Path)
	if strings.HasPrefix(name, ".") {
		name = "recovered-" + name
	}
	target := filepath.Join(dir, name)
	if err := checkMountOverlap(target); err != nil {
		return "", err
	}
	protected := []string{s.dir, filepath.Join(home, ".config"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("RCLONE_CONFIG")}
	for _, j := range s.Jobs {
		protected = append(protected, j.Local)
	}
	for _, root := range protected {
		if root == "" {
			continue
		}
		resolved, _ := filepath.EvalSymlinks(root)
		for _, path := range []string{filepath.Clean(root), resolved} {
			if path != "" && strings.HasPrefix(target+"/", strings.TrimSuffix(path, "/")+"/") {
				return "", errors.New("Choose a folder outside synced folders, Drive state and configuration.")
			}
		}
	}
	return target, nil
}

func planRestore(s *workerState, entry versionEntry, dir string) (restorePlan, error) {
	target, err := restoreTarget(s, entry, dir)
	if err != nil {
		return restorePlan{}, err
	}
	parent, err := openRestoreDir(dir)
	if err != nil {
		return restorePlan{}, err
	}
	defer parent.Close()
	info, err := parent.Stat()
	if err != nil {
		return restorePlan{}, err
	}
	if _, err := os.Lstat(fmt.Sprintf("/proc/self/fd/%d/%s", parent.Fd(), filepath.Base(target))); err == nil {
		return restorePlan{}, errors.New("A file or folder with this name already exists. Choose another folder.")
	} else if !os.IsNotExist(err) {
		return restorePlan{}, err
	}
	return restorePlan{Destination: target, Identity: fileIdentity(info)}, nil
}

func matchesLocalVersion(info os.FileInfo, entry versionEntry) bool {
	id := fileIdentity(info)
	return info.Mode().IsRegular() && entry.ID == fmt.Sprintf("%d:%d", id[0], id[1]) &&
		entry.Size == info.Size() && entry.Modified == info.ModTime().UTC().Format(time.RFC3339Nano)
}

func (s *workerState) readRestoreSource(root, side string, entry versionEntry, out *os.File) error {
	if side == "remote" {
		// cat on a directory would concatenate descendants. Filter the archive
		// by one literal path and distinguish missing files from empty files.
		account, archive, _ := strings.Cut(root, ":")
		prefs, err := loadPreferences(s.dir)
		if err != nil {
			return err
		}
		args := []string{"cat", account + ":", "--files-from-raw", "-", "--error-on-no-transfer",
			"--no-traverse=false", "--ignore-case=false", "--copy-links=false", "--links=false",
			"--local-links=false", "--drive-skip-shortcuts", "--sftp-skip-links"}
		cmd := exec.Command("rclone", prefs.transferArgs(args)...)
		cmd.Stdin = strings.NewReader(archive + "/" + entry.Path + "\n")
		cmd.Stdout = out
		if err := cmd.Run(); err != nil {
			return errors.New("Could not read the archived file from the remote.")
		}
		return nil
	}
	path := filepath.Join(root, entry.Path)
	parent, err := openRestoreDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer parent.Close()
	fd, err := syscall.Openat(int(parent.Fd()), filepath.Base(path), syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	src := os.NewFile(uintptr(fd), path)
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if !matchesLocalVersion(info, entry) {
		return errVersionChanged
	}
	_, err = io.Copy(out, src)
	return err
}

func restoreCopy(s *workerState, j *mapping, side string, entry versionEntry, plan restorePlan) error {
	root, err := versionRoot(s, j, side)
	if err != nil {
		return err
	}
	dir := filepath.Dir(plan.Destination)
	target, err := restoreTarget(s, entry, dir)
	if err != nil || target != plan.Destination {
		return errVersionChanged
	}
	parent, err := openRestoreDir(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	info, err := parent.Stat()
	if err != nil || !slices.Equal(fileIdentity(info), plan.Identity) {
		return errVersionChanged
	}
	// Keep staging, cleanup and no-replace publication in this same directory,
	// even if it is renamed while rclone runs.
	pinned := fmt.Sprintf("/proc/self/fd/%d", parent.Fd())
	tmp, err := os.CreateTemp(pinned, ".drive-restore-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := s.readRestoreSource(root, side, entry, tmp); err != nil {
		tmp.Close()
		return err
	}
	staged, err := tmp.Stat()
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if staged.Size() != entry.Size {
		return errVersionChanged
	}
	// rclone cat reads by path, not by version ID. A same-size replacement
	// during the download must not pass on byte count alone.
	if side == "remote" {
		if err := recheckRemoteVersion(root, entry); err != nil {
			return err
		}
	}
	current, err := planRestore(s, entry, dir)
	if err != nil {
		return err
	}
	file, err := os.Lstat(tmp.Name())
	if err != nil || !os.SameFile(staged, file) || file.Size() != entry.Size ||
		current.Destination != plan.Destination || !slices.Equal(current.Identity, plan.Identity) {
		return errVersionChanged
	}
	return os.Link(tmp.Name(), filepath.Join(pinned, filepath.Base(plan.Destination)))
}
