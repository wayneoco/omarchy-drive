package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// An outstanding session is a recovery obligation, not proof of a live mount.
// Only a verified clean shutdown clears it. Never discard the cached files.
type writeSession struct {
	Account
	Config   string `json:"config"`
	Binding  string `json:"binding"`
	Token    string `json:"token"`
	CacheMax int    `json:"cacheMax"`
	Reserve  int    `json:"reserve"`
}

func writePrefix() string { return fmt.Sprintf("omarchy-drive-write-%d-", os.Geteuid()) }
func writeToken(token string) bool {
	suffix, ok := strings.CutPrefix(token, writePrefix())
	return ok && len(suffix) == 32 && strings.Trim(suffix, "0123456789abcdef") == ""
}
func cacheKey(name string) string      { return fmt.Sprintf("%x", sha256.Sum256([]byte(name))) }
func cacheDir(dir, name string) string { return filepath.Join(dir, "write-cache", cacheKey(name)) }
func validLimits(max, reserve int) bool {
	return max >= 1 && max <= 1024 && reserve >= 1 && reserve <= 1024
}
func parseLimits(args []string) (int, int, error) {
	if len(args) == 2 {
		m, e := strconv.Atoi(args[0])
		r, f := strconv.Atoi(args[1])
		if e == nil && f == nil && validLimits(m, r) {
			return m, r, nil
		}
	}
	return 0, 0, errors.New("Choose a cache target and free-space reserve of 1–1024 GiB each.")
}

func privateDir(path string, create bool) error {
	if create {
		if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
			return err
		}
	}
	f, err := openRestoreDir(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("Drive needs a private cache and socket directory owned by you.")
	}
	return nil
}

func readSession(path string) (writeSession, error) {
	// JSON null, like an absent field, must never mean a clean session.
	s := writeSession{Token: "missing"}
	if err := privateDir(path, false); err != nil {
		return s, err
	}
	data, err := os.ReadFile(filepath.Join(path, "session.json"))
	if err != nil || decodeStrict(data, &s) != nil || !s.Account.valid() || !mountNameOK(s.Name) ||
		filepath.Base(path) != cacheKey(s.Name) || !filepath.IsAbs(s.Config) || !validLimits(s.CacheMax, s.Reserve) ||
		len(s.Binding) != 64 || strings.Trim(s.Binding, "0123456789abcdef") != "" || (s.Token != "" && !writeToken(s.Token)) {
		return s, errors.New("Cannot verify the writable cache session. Preserve the cache and inspect its session.json.")
	}
	return s, nil
}

func sessions(dir string) (map[string]writeSession, error) {
	result := map[string]writeSession{}
	root := filepath.Join(dir, "write-cache")
	if err := privateDir(root, false); errors.Is(err, os.ErrNotExist) {
		return result, nil
	} else if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var problem error
	for _, e := range entries {
		s, err := readSession(filepath.Join(root, e.Name()))
		if err != nil {
			problem = err
			continue // Never strand another verified mount.
		}
		result[s.Name] = s
	}
	return result, problem
}

func sessionFor(cache map[string]writeSession, token string) (writeSession, error) {
	for _, s := range cache {
		if s.Token == token && writeToken(token) {
			return s, nil
		}
	}
	return writeSession{}, errors.New("Cannot verify writable session. Preserve the cache and check session.json.")
}

func checkWritableConflict(a Account) error {
	dir, err := workerDir()
	if err != nil {
		return err
	}
	conflict := errors.New("Unmount or recover this account’s writable mount before transferring files.")
	path := cacheDir(dir, a.Name)
	if _, err := os.Lstat(path); err == nil {
		w, err := readSession(path)
		if err != nil {
			return err
		}
		if w.Token != "" {
			return conflict
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// A missing or replaced marker must not release a still-mounted remote.
	records, err := mountedFilesystems()
	if err != nil {
		return err
	}
	var cache map[string]writeSession
	for _, r := range records {
		if r.Owned && !r.ReadOnly {
			if cache == nil {
				cache, _ = sessions(dir)
			}
			w, err := sessionFor(cache, r.Source)
			if err != nil || w.Name == a.Name {
				return conflict
			}
		}
	}
	return nil
}

// systemd --collect removes exited units. Never give two processes the same cache.
func awaitStopped(token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	for {
		raw, err := exec.CommandContext(ctx, "systemctl", "--user", "show", token+".service", "--property=ActiveState", "--value").Output()
		if err != nil {
			break
		}
		switch strings.TrimSpace(string(raw)) {
		case "inactive", "failed":
			return nil
		case "deactivating", "active":
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
				continue
			}
		}
		break
	}
	return errors.New("Cannot confirm the previous mount has stopped. Refresh and retry before using this cache.")
}

// Catch changes such as a repointed alias without storing the configuration
// or treating routine OAuth token refreshes as account changes. Credentials
// are redacted, so the user must still confirm the original account.
func configBinding(config string, a Account) (string, error) {
	// Writable recovery depends on the tested VFS metadata and queue APIs.
	var major, minor, patch int
	if n, _ := fmt.Sscanf(rcloneVersion(), "rclone v%d.%d.%d", &major, &minor, &patch); n != 3 || major != 1 || minor < 76 {
		return "", errors.New("Writable mounts require rclone 1.76 or newer in the 1.x series. Read-only mounts remain available.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "--config", config, "config", "redacted", "--", a.Name).Output()
	if err != nil || !strings.HasPrefix(string(out), "["+a.Name+"]\n") {
		return "", errors.New("Cannot verify the writable remote configuration.")
	}
	return fmt.Sprintf("%x", sha256.Sum256(out)), nil
}

func startSession(dir, config, token string, e mountEntry) error {
	binding, err := configBinding(config, e.Account)
	if err != nil {
		return err
	}
	path := cacheDir(dir, e.Name)
	if err := privateDir(filepath.Dir(path), true); err != nil {
		return err
	}
	if err := privateDir(filepath.Dir(writableSocket(token)), true); err != nil {
		return err
	}
	s := writeSession{Account: e.Account, Config: config, Binding: binding, Token: token, CacheMax: e.CacheMax, Reserve: e.Reserve}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		if e.Recovery {
			return errors.New("Original cache missing. Do not start recovery.")
		}
		return createSession(dir, s)
	} else if err != nil {
		return err
	}
	old, err := readSession(path)
	if err != nil {
		return err
	}
	if old.Account != e.Account || old.Config != config || old.Binding != binding || old.Token != e.Token || e.Recovery != (old.Token != "") {
		return errors.New("Mount or configuration changed. Verify the original account and refresh.")
	}
	if e.Recovery {
		if err := awaitStopped(old.Token); err != nil {
			return err
		}
	}
	if err := verifyCache(path, e.Recovery); err != nil {
		return err
	}
	return saveJSON(path, "session", s)
}

// The caller holds the Drive lock. Stage outside write-cache so a process
// interrupted before publication cannot leave an unmarked account directory.
// Only the final path is ever passed to rclone; after rename the token must
// survive even if starting the mount fails.
func createSession(dir string, s writeSession) error {
	stage, err := os.MkdirTemp(dir, ".write-cache-init-*")
	if err != nil {
		return err
	}
	if err := saveJSON(stage, "session", s); err != nil {
		_ = os.Remove(stage)
		return errors.New("Could not save the initial writable session. Check disk space and permissions, then retry.")
	}
	if err := os.Rename(stage, cacheDir(dir, s.Name)); err != nil {
		// Never recursively delete a directory or fall back to copying.
		_ = os.Remove(filepath.Join(stage, "session.json"))
		_ = os.Remove(stage)
		if errors.Is(err, syscall.EXDEV) {
			return errors.New("Drive state and write-cache must be on the same mount to initialize a writable account.")
		}
		return err
	}
	return nil
}

func writableArgs(dir string, a Account, token string) ([]string, error) {
	path := cacheDir(dir, a.Name)
	s, err := readSession(path)
	if err != nil {
		return nil, err
	}
	if s.Account != a || s.Token != token || s.Config != os.Getenv("RCLONE_CONFIG") || !writeToken(token) {
		return nil, errors.New("Writable session changed.")
	}
	binding, err := configBinding(s.Config, a)
	if err != nil || binding != s.Binding {
		return nil, errors.New("Writable remote configuration changed before startup.")
	}
	socket := writableSocket(token)
	if err := privateDir(filepath.Dir(socket), false); err != nil {
		return nil, err
	}
	return []string{"--vfs-cache-mode=writes", "--cache-dir=" + path, fmt.Sprintf("--vfs-cache-max-size=%dG", s.CacheMax), fmt.Sprintf("--vfs-cache-min-free-space=%dG", s.Reserve), "--rc", "--rc-addr=unix://" + socket}, nil
}

// After the FUSE detach, a last close may have raced the preflight queue check.
// Refuse to retire the recovery token on dirty or unrecognizable rclone metadata.
func verifyCache(path string, recovery bool) error {
	incomplete := errors.New("Incomplete writable cache. Preserve both vfs and vfsMeta and inspect them before recovery.")
	// Check both directions before rclone can prune or reinterpret an orphan.
	for _, tree := range []string{"vfs", "vfsMeta"} {
		root := filepath.Join(path, tree)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if p == root && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return errors.New("Unexpected cache metadata file.")
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			if tree == "vfs" {
				file, err := os.Lstat(filepath.Join(path, "vfsMeta", rel))
				if err != nil || !file.Mode().IsRegular() {
					return incomplete
				}
				return nil
			}
			file, err := os.Lstat(filepath.Join(path, "vfs", rel))
			if err != nil || !file.Mode().IsRegular() {
				return incomplete
			}
			raw, err := os.ReadFile(p)
			if err != nil || !validCacheRecord(raw, file.Size(), recovery) {
				return errors.New("Unverified or pending writes remain. Keep the cache and use Recover in Mounts.")
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Match rclone's on-disk VFS item format, including its timestamps and
// byte ranges. A newly created file has no remote to fill missing ranges.
func validCacheRecord(raw []byte, size int64, recovery bool) bool {
	var m struct {
		Dirty          *bool
		Size           *int64
		ModTime, ATime *time.Time
		Fingerprint    *string
		Rs             json.RawMessage
	}
	if json.Unmarshal(raw, &m) != nil || m.Dirty == nil || (*m.Dirty && !recovery) || m.Size == nil || *m.Size != size || m.ModTime == nil || m.ATime == nil || m.Fingerprint == nil {
		return false
	}
	var ranges []struct{ Pos, Size *int64 }
	if json.Unmarshal(m.Rs, &ranges) != nil {
		return false
	}
	var end int64
	for _, r := range ranges {
		if r.Pos == nil || r.Size == nil || *r.Pos < end || *r.Size <= 0 || *r.Size > size-*r.Pos || (*m.Fingerprint == "" && *r.Pos != end) {
			return false
		}
		end = *r.Pos + *r.Size
	}
	return end == size || *m.Fingerprint != ""
}

func finishSession(dir string, s writeSession) error {
	if err := awaitStopped(s.Token); err != nil {
		return err
	}
	path := cacheDir(dir, s.Name)
	if err := verifyCache(path, false); err != nil {
		return err
	}
	s.Token = ""
	return saveJSON(path, "session", s)
}
