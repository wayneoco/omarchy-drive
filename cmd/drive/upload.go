package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

var errUploadChanged = errors.New("Upload source changed or unavailable. Select the file or folder again.")

var errUploadPrivate = errors.New("Choose an upload source outside private folders, configuration and Drive state. Avoid hard links and nested mounts.")

func uploadContains(parent, path string) bool {
	return path == parent || strings.HasPrefix(path, strings.TrimSuffix(parent, "/")+"/")
}

// Resolve bind aliases to the same device and filesystem-relative path. The
// longest mount point wins; ambiguous stacked mounts cannot be verified.
func uploadLocation(path string, mounts []mountRecord) (string, error) {
	var best mountRecord
	ambiguous := false
	for _, m := range mounts {
		if len(m.Path) < len(best.Path) || !uploadContains(m.Path, path) {
			continue
		}
		ambiguous = len(best.Path) == len(m.Path)
		best = m
	}
	if ambiguous || best.Device == "" || !filepath.IsAbs(best.Root) {
		return "", errUploadPrivate
	}
	return filepath.Join(best.Device, best.Root, strings.TrimPrefix(path, best.Path)), nil
}

func checkUploadMounts(path string, protected []string, mounts []mountRecord) error {
	source, err := uploadLocation(path, mounts)
	if err != nil {
		return err
	}
	for _, m := range mounts {
		// A bind of a Drive subdirectory has a different mount root but
		// shares the owned FUSE device. Never upload through either name.
		if m.Owned && uploadContains(m.Device, source) {
			return errUploadPrivate
		}
		if m.Path != path && uploadContains(path, m.Path) {
			return errUploadPrivate
		}
	}
	for _, root := range protected {
		location, err := uploadLocation(root, mounts)
		if err != nil || uploadContains(source, location) || uploadContains(location, source) {
			return errUploadPrivate
		}
	}
	return nil
}

func uploadPathAllowed(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !utf8.ValidString(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return errUploadChanged
	}
	mounts, err := mountedFilesystems()
	if err != nil {
		return err
	}
	if err := checkMountOverlapIn(path, mounts); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if uploadContains(path, home) || strings.HasPrefix(path, home+"/.") {
		return errUploadPrivate
	}
	homeLocation, err := uploadLocation(home, mounts)
	if err != nil {
		return err
	}
	source, err := uploadLocation(path, mounts)
	if err != nil || uploadContains(source, homeLocation) || strings.HasPrefix(source, homeLocation+"/.") {
		return errUploadPrivate
	}
	state, err := workerDir()
	if err != nil {
		return err
	}
	config, err := mountConfigPath()
	if err != nil {
		return err
	}
	// Protect both descendants and ancestors, including a visible location
	// reached through a symlink from a standard private directory.
	var protected []string
	for _, root := range []string{state, filepath.Join(home, ".config"), os.Getenv("XDG_CONFIG_HOME"), config, "/proc", "/sys", "/dev"} {
		if root == "" {
			continue
		}
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil && !os.IsNotExist(err) {
			return errUploadPrivate
		}
		root = filepath.Clean(root)
		if uploadContains(path, root) || uploadContains(root, path) {
			return errUploadPrivate
		}
		protected = append(protected, root)
		if resolved != "" && resolved != root {
			protected = append(protected, resolved)
		}
	}
	return checkUploadMounts(path, protected, mounts)
}

// Never follow a user-selected link. Pin the selected object through rclone
// startup, not just until the last pathname comparison in the worker.
func openUpload(path string) (*os.File, os.FileInfo, error) {
	if err := uploadPathAllowed(path); err != nil {
		return nil, nil, err
	}
	parent, err := openRestoreDir(filepath.Dir(path))
	if err != nil {
		return nil, nil, errUploadChanged
	}
	defer parent.Close()
	fd, err := syscall.Openat(int(parent.Fd()), filepath.Base(path), syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, errUploadChanged
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		file.Close()
		return nil, nil, errUploadChanged
	}
	if err := checkUploadLinks(file, info); err != nil {
		file.Close()
		return nil, nil, errUploadPrivate
	}
	return file, info, nil
}

// A hard link can expose a private file under an unrelated name. Walk the
// pinned tree without following symlinks, matching rclone's folder policy.
func checkUploadLinks(file *os.File, info os.FileInfo) error {
	if !info.IsDir() {
		if info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return errUploadPrivate
		}
		return nil
	}
	return filepath.WalkDir(fmt.Sprintf("/proc/self/fd/%d/.", file.Fd()), func(_ string, entry os.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		child, err := entry.Info()
		if err != nil || child.Sys().(*syscall.Stat_t).Nlink != 1 {
			return errUploadPrivate
		}
		return nil
	})
}

func uploadToken(path string, info os.FileInfo) string {
	stat := info.Sys().(*syscall.Stat_t)
	identity := fmt.Sprintf("%q:%d:%d:%d:%d:%v", path, stat.Dev, stat.Ino, info.Mode(), info.Size(), stat.Ctim)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(identity)))
}

func reviewUpload(path, kind string) (string, error) {
	file, info, err := openUpload(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if (kind != "file" && kind != "folder") || info.IsDir() != (kind == "folder") {
		return "", errUploadChanged
	}
	return uploadToken(path, info), nil
}

func (s *workerState) upload(j *mapping, prefix, remote, token string) error {
	file, info, err := openUpload(j.Local)
	if err != nil {
		return err
	}
	defer file.Close()
	if uploadToken(j.Local, info) != token {
		return errUploadChanged
	}
	// ExtraFiles puts the lock at fd 3 and the upload source at fd 4.
	args := []string{"copy", "/proc/self/fd/4", prefix + remote}
	if !info.IsDir() {
		// Follow only the descriptor of this verified regular file. Never
		// enable link traversal for a recursive source or the destination.
		args = []string{"copyto", ":local,copy_links=true:/proc/self/fd/4", prefix + filepath.Join(remote, filepath.Base(j.Local))}
	}
	args = append(args, "--ignore-existing", "--copy-links=false", "--links=false", "--local-links=false")
	return s.transfer(j, args, time.Now(), file)
}
