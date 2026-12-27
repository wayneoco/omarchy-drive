package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// The kernel mount table, not a saved preference, is the authority for
// mounted accounts. A new device name identifies each individual mount.
type mountEntry struct {
	Account
	Path    string `json:"path"`
	Status  string `json:"status"`
	Token   string `json:"token"`
	Problem string `json:"problem"`
}

func cloudRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) || filepath.Clean(home) != home || home == "/" {
		return "", errors.New("Cannot determine the local home directory.")
	}
	return filepath.Join(home, "Cloud"), nil
}

func mountNameOK(name string) bool {
	return safeComponent(name) && !strings.HasPrefix(name, ".") && strings.TrimSpace(name) == name && len(name) <= 255
}

func mountTarget(s *workerState, account Account, cloud string, records []mountRecord) mountEntry {
	entry := mountEntry{Account: account, Status: "blocked"}
	if !mountNameOK(account.Name) {
		entry.Problem = "Choose a non-hidden remote name without surrounding spaces."
		return entry
	}
	entry.Path = filepath.Join(cloud, account.Name)
	for _, record := range records {
		if record.Path == cloud || strings.HasPrefix(record.Path, entry.Path+"/") || (record.Path == entry.Path && (!record.Owned || entry.Token != "")) {
			entry.Problem = "Another filesystem uses this location."
			return entry
		}
		if record.Path == entry.Path {
			entry.Token = record.Source
		}
	}
	if entry.Token != "" {
		entry.Status = "mounted"
		return entry
	}
	if s == nil {
		entry.Problem = "Check Drive mapping state before mounting."
		return entry
	}
	for _, j := range s.Jobs {
		if remoteOverlap(entry.Path, j.Local) {
			entry.Problem = "This location overlaps a synced folder."
			return entry
		}
	}
	if err := checkMountDir(entry.Path, false); err != nil {
		entry.Problem = err.Error()
		return entry
	}
	if err := mountPrerequisites(); err != nil {
		entry.Problem = err.Error()
		return entry
	}
	entry.Status = "available"
	return entry
}

func mountPrerequisites() error {
	if _, err := exec.LookPath("fusermount3"); err != nil {
		return errors.New("Install fuse3 to mount cloud accounts.")
	}
	if err := syscall.Access("/dev/fuse", 6); err != nil {
		return errors.New("FUSE is unavailable. Check access to /dev/fuse.")
	}
	return nil
}

// Never hide existing files, follow a symlink, repurpose a shared directory,
// or delete a mountpoint on unmount. rclone also enforces non-empty checks.
func checkMountDir(target string, create bool) error {
	for _, path := range []string{filepath.Dir(target), target} {
		if create {
			if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
				return err
			}
		}
		dir, err := openRestoreDir(path)
		if errors.Is(err, os.ErrNotExist) && !create {
			return nil
		}
		if err != nil {
			return errors.New("Use real, accessible directories under ~/Cloud, not links.")
		}
		defer dir.Close()
		info, err := dir.Stat()
		if err != nil || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0022 != 0 {
			return errors.New("Use directories you own without group or public write access.")
		}
		if path == target {
			if _, err := dir.Readdirnames(1); err != io.EOF {
				return errors.New("The mount folder must be empty. Drive will not hide or remove files.")
			}
		}
	}
	return nil
}

func listMounts() ([]mountEntry, error) {
	cloud, err := cloudRoot()
	if err != nil {
		return nil, err
	}
	s, stateErr := readState()
	if stateErr != nil {
		s = nil
	}
	records, err := mountedFilesystems()
	if err != nil {
		return nil, err
	}
	accounts, configErr := configured()
	// Discover existing mounts from the kernel even after a config change or
	// a renamed Cloud folder. Never label a session with a new account type.
	entries := make([]mountEntry, 0, len(accounts))
	for _, r := range records {
		if !r.Owned {
			continue
		}
		a := mountedAccount(r)
		e := mountEntry{Account: a, Path: r.Path, Token: r.Source, Status: "mounted"}
		if !slices.Contains(accounts, a) || r.Path != filepath.Join(cloud, a.Name) {
			e.Problem = "Account or location changed. Unmount before mounting again."
		}
		if !uniqueMount(records, r.Path, r.Source) {
			e.Status = "blocked"
			e.Problem = "Overlapping mounts. Inspect the mount location first."
		}
		entries = append(entries, e)
	}
	if configErr != nil && len(entries) == 0 {
		return nil, configErr
	}
	for _, a := range accounts {
		if !slices.ContainsFunc(entries, func(e mountEntry) bool { return e.Name == a.Name || e.Path == filepath.Join(cloud, a.Name) }) {
			entries = append(entries, mountTarget(s, a, cloud, records))
		}
	}
	return entries, nil
}

func mountRequest(action string, args []string) (any, error) {
	if action == "mounts" && len(args) == 0 {
		return listMounts()
	}
	if action == "unmount" || action == "open-mount" {
		return accessMount(action, args)
	}
	var a Account
	if action != "mount" || len(args) != 2 || decodeStrict([]byte(args[0]), &a) != nil || !a.valid() || !mountNameOK(a.Name) {
		return nil, errors.New("Invalid mount request.")
	}
	token := args[1]
	cloud, err := cloudRoot()
	if err != nil {
		return nil, err
	}
	err = withWorkerLock(func(s *workerState) error {
		if s.Active != "" {
			return errors.New("Resolve the interrupted transfer first.")
		}
		records, err := mountedFilesystems()
		if err != nil {
			return err
		}
		entry := mountTarget(s, a, cloud, records)
		if entry.Status == "blocked" {
			return errors.New(entry.Problem)
		}
		if entry.Token != token {
			return errors.New("Mount changed. Refresh Mounts and try again.")
		}
		if entry.Status == "available" {
			if _, err := require(a); err != nil {
				return err
			}
			if err := checkMountDir(entry.Path, true); err != nil {
				return err
			}
			return startMount(entry)
		}
		return errors.New("This account is already mounted.")
	})
	return nil, err
}

func uniqueMount(records []mountRecord, path, token string) bool {
	found := false
	for _, r := range records {
		if r.Path != path {
			continue
		}
		if found || !r.Owned || r.Source != token {
			return false
		}
		found = true
	}
	return found
}

func mountedAccount(record mountRecord) Account {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "systemctl", "--user", "show", record.Source+".service", "--property=Description", "--value").Output()
	var a Account
	if err == nil && json.Unmarshal([]byte(strings.TrimPrefix(string(raw), "Omarchy Drive: ")), &a) == nil && a.valid() {
		return a
	}
	return Account{Name: filepath.Base(record.Path), Type: "existing mount"}
}

func accessMount(action string, args []string) (any, error) {
	if len(args) != 2 || !filepath.IsAbs(args[0]) {
		return nil, errors.New("Invalid mount request.")
	}
	var result any
	err := withDriveLock(func() error {
		records, err := mountedFilesystems()
		if err != nil {
			return err
		}
		if !uniqueMount(records, args[0], args[1]) {
			return errors.New("Mount changed. Refresh Mounts and try again.")
		}
		switch action {
		case "open-mount":
			result = (&url.URL{Scheme: "file", Path: args[0]}).String()
			return nil
		case "unmount":
			// Normal FUSE unmount fails on busy files. Never force or lazy-detach.
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if exec.CommandContext(ctx, "fusermount3", "-u", "--", args[0]).Run() != nil {
				return errors.New("Cannot unmount. Close files and terminals in the mount, then refresh and retry.")
			}
			return nil
		}
		return errors.New("Invalid mount operation.")
	})
	return result, err
}

// Run inside the transient user unit. Verify the same account in the service
// environment, then replace this process so systemd supervises rclone directly.
func serveMount(args []string) error {
	prefix := fmt.Sprintf("omarchy-drive-mount-%d-", os.Geteuid())
	if len(args) != 3 || os.Getenv("NOTIFY_SOCKET") == "" || !strings.HasPrefix(args[2], prefix) {
		return errors.New("Expected a Drive mount service.")
	}
	id, err := hex.DecodeString(strings.TrimPrefix(args[2], prefix))
	if err != nil || len(id) != 16 {
		return errors.New("Invalid mount identity.")
	}
	a := Account{Name: args[0], Type: args[1]}
	if !a.valid() || !mountNameOK(a.Name) {
		return errors.New("Invalid mount account.")
	}
	if err := checkMountEnv(); err != nil {
		return err
	}
	if !filepath.IsAbs(os.Getenv("RCLONE_CONFIG")) {
		return errors.New("Missing rclone configuration path.")
	}
	remote, err := require(a)
	if err != nil {
		return err
	}
	cloud, err := cloudRoot()
	if err != nil {
		return err
	}
	s, err := readState()
	if err != nil {
		return err
	}
	records, err := mountedFilesystems()
	if err != nil {
		return err
	}
	entry := mountTarget(s, a, cloud, records)
	if s.Active != "" || entry.Status != "available" {
		return errors.New("Mount location unavailable or transfer interrupted.")
	}
	bin, err := exec.LookPath("rclone")
	if err != nil {
		return err
	}
	prefs, err := loadPreferences(s.dir)
	if err != nil {
		return err
	}
	command := []string{bin, "mount", remote, entry.Path, "--read-only", "--vfs-cache-mode=off", "--devname", args[2], "--umask=077", "--allow-other=false", "--allow-root=false", "--allow-non-empty=false", "--daemon=false", "--rc=false", "--copy-links=false", "--links=false", "--local-links=false"}
	return syscall.Exec(bin, prefs.transferArgs(command), os.Environ())
}

// A transient unit can inherit a different environment from the desktop.
// Use the exact file rclone resolved and refuse implicit backend overrides.
func checkMountEnv() error {
	for _, pair := range os.Environ() {
		key, val, _ := strings.Cut(pair, "=")
		if val == "" || !strings.HasPrefix(key, "RCLONE_") {
			continue
		}
		switch key {
		case "RCLONE_CONFIG", "RCLONE_CONFIG_PASS", "RCLONE_PASSWORD_COMMAND", "RCLONE_BWLIMIT":
		default:
			return errors.New("Mounts require file-based rclone settings. Remove rclone environment overrides first.")
		}
	}
	return nil
}

func mountConfigPath() (string, error) {
	if err := checkMountEnv(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "config", "file").Output()
	_, path, ok := strings.Cut(strings.TrimSuffix(string(out), "\n"), "\n")
	if err != nil || !ok || !filepath.IsAbs(path) || strings.ContainsAny(path, "\n\r") {
		return "", errors.New("Cannot locate the rclone configuration file.")
	}
	return path, nil
}

func startMount(entry mountEntry) error {
	id, err := randomID()
	if err != nil {
		return err
	}
	token := fmt.Sprintf("omarchy-drive-mount-%d-%s", os.Geteuid(), id)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	config, err := mountConfigPath()
	if err != nil {
		return err
	}
	description, err := json.Marshal(entry.Account)
	if err != nil {
		return err
	}
	args := []string{"--user", "--quiet", "--collect", "--expand-environment=no", "--service-type=notify", "--unit=" + token,
		"--description=Omarchy Drive: " + string(description), "--property=TimeoutStartSec=30s", "--property=UMask=0077", "--setenv=HOME", "--setenv=RCLONE_CONFIG=" + config}
	args = append(args, "--", exe, "serve-mount", entry.Name, entry.Type, token)
	if err := exec.Command("systemd-run", args...).Run(); err != nil {
		return fmt.Errorf("Cannot start the read-only mount. Check FUSE and the remote. See journalctl --user -u %s", token)
	}
	records, err := mountedFilesystems()
	if err == nil && uniqueMount(records, entry.Path, token) {
		return nil
	}
	if exec.Command("systemctl", "--user", "stop", token+".service").Run() != nil {
		return fmt.Errorf("Cannot verify or stop %s.service. Inspect the unit before retrying.", token)
	}
	return errors.New("Mount could not be verified. Refresh Mounts before retrying.")
}
