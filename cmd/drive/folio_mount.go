package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var (
	errLinkMount  = errors.New("Cannot verify this Google Drive mount or file. Check Mounts and refresh the folder.")
	errLinkWrites = errors.New("Cannot verify a clean writable mount. Close editors and check uploads in Mounts before retrying.")
)

// rclone redacts both root_folder_id and team_drive as XXX. Include the
// actual namespace IDs, not tokens, in the transient mount fingerprint.
func mountLinkBinding(config string, a Account, binding string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Request only this remote. Never log, return or persist the config.
	raw, err := exec.CommandContext(ctx, "rclone", "--config", config, "config", "show", "--", a.Name).Output()
	defer clear(raw)
	if err != nil || !bytes.HasPrefix(raw, []byte("["+a.Name+"]\n")) {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s", config, binding)
	confirmedDrive := false
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		key, value, ok := bytes.Cut(line, []byte{'='})
		if !ok {
			continue
		}
		switch name := string(bytes.TrimSpace(key)); name {
		case "type":
			if confirmedDrive || !bytes.Equal(bytes.TrimSpace(value), []byte("drive")) {
				return ""
			}
			confirmedDrive = true
		case "root_folder_id", "team_drive":
			fmt.Fprintf(h, "\x00%s=%s", name, bytes.TrimSpace(value))
		}
	}
	// rclone can return a header and a diagnostic with exit status zero
	// when the remote disappears between discovery and config show.
	if !confirmedDrive {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func linkMount(path string, records []mountRecord) (mountRecord, bool) {
	for _, m := range records {
		if m.Owned && strings.HasPrefix(path, m.Path+"/") {
			return m, true
		}
	}
	return mountRecord{}, false
}

// Require the original whole-account path, not a bind alias, moved mount,
// stacked mount or a subtree that now belongs to another filesystem.
func validLinkMount(m mountRecord, a Account, records []mountRecord) bool {
	cloud, err := cloudRoot()
	if err != nil || a.Type != "drive" || !mountNameOK(a.Name) || m.Path != filepath.Join(cloud, a.Name) || !m.Owned || m.MountID == "" || !uniqueMount(records, m.Path, m.Source) {
		return false
	}
	found := false
	for _, r := range records {
		if r == m {
			found = true
			continue
		}
		if r.Path == cloud || strings.HasPrefix(r.Path, m.Path+"/") || r.Source == m.Source || r.Device == m.Device {
			return false
		}
	}
	return found
}

// O_PATH pins the FUSE node for stat without opening a VFS reader or downloading data.
func pinMountedFile(path string, m mountRecord) (*os.File, os.FileInfo, error) {
	parent, err := openRestoreDir(filepath.Dir(path))
	if err != nil {
		return nil, nil, errLinkMount
	}
	defer parent.Close()
	const oPath = 0x200000 // Linux O_PATH
	fd, err := syscall.Openat(int(parent.Fd()), filepath.Base(path), oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, errLinkMount
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	data, readErr := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", fd))
	if err != nil || !info.Mode().IsRegular() || readErr != nil || !strings.Contains(string(data), "\nmnt_id:\t"+m.MountID+"\n") {
		file.Close()
		return nil, nil, errLinkMount
	}
	return file, info, nil
}

func (s *workerState) checkLinkSession(m mountRecord, d mountDescription) error {
	records, err := mountedFilesystems()
	if err != nil || !validLinkMount(m, d.Account, records) || describeMount(m) != d {
		return errLinkMount
	}
	config, err := mountConfigPath()
	if err != nil {
		return errLinkMount
	}
	if _, err := require(d.Account); err != nil {
		return errLinkMount
	}
	binding, err := configBinding(config, d.Account)
	if err != nil || d.LinkBinding == "" || mountLinkBinding(config, d.Account, binding) != d.LinkBinding {
		return errLinkMount
	}
	if m.ReadOnly {
		if checkWritableConflict(d.Account) != nil {
			return errLinkMount
		}
		return nil
	}
	cache, err := sessions(s.dir)
	if err != nil {
		return errLinkWrites
	}
	w, err := sessionFor(cache, m.Source)
	if err != nil || w.Account != d.Account || w.Config != config {
		return errLinkWrites
	}
	if w.Binding != binding {
		return errLinkWrites
	}
	return checkLinkCache(cacheDir(s.dir, d.Name), writableRC(writableSocket(m.Source)))
}

func checkLinkCache(path string, socket writableRC) error {
	// An editor can dirty a cache file before it reaches the upload queue.
	if socket.checkIdle() != nil || verifyCache(path, false) != nil {
		return errLinkWrites
	}
	return nil
}

func (s *workerState) mountedFileID(path string, m mountRecord) (string, error) {
	d := describeMount(m)
	if err := s.checkLinkSession(m, d); err != nil {
		return "", err
	}
	file, info, err := pinMountedFile(path, m)
	if err != nil {
		return "", err
	}
	defer file.Close()
	rel := strings.TrimPrefix(path, m.Path+"/")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	id, err := mountedRemoteID(ctx, d.Account, rel, info)
	if err != nil {
		return "", err
	}
	if err := s.checkLinkSession(m, d); err != nil {
		return "", err
	}
	again, current, err := pinMountedFile(path, m)
	if err != nil {
		return "", err
	}
	defer again.Close()
	if !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
		return "", errLinkMount
	}
	return id, nil
}

// FUSE exposes size and modification time, not a Google object ID. Match
// those attributes and require two consistent, unambiguous remote listings.
func mountedRemoteID(ctx context.Context, a Account, rel string, info os.FileInfo) (string, error) {
	var first linkEntry
	for i := 0; i < 2; i++ {
		e, err := linkLookup(ctx, a.Name+":", rel, nil, linkMounted)
		if err != nil {
			return "", errLinkRemote
		}
		modified, err := time.Parse(time.RFC3339Nano, e.ModTime)
		if err != nil || !modified.Equal(info.ModTime()) || e.Size != info.Size() || !linkDigest.MatchString(e.Hashes["sha256"]) {
			return "", errLinkMount
		}
		if i == 0 {
			first = e
		} else if e.ID != first.ID || e.parents != first.parents || e.Hashes["sha256"] != first.Hashes["sha256"] {
			return "", errLinkMount
		}
	}
	return first.ID, nil
}
