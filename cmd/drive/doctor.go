package main

import (
	"os"
	"path/filepath"
	"syscall"
)

// Return only fixed categories. Never return raw state, paths, session tokens
// or error text, and never call the worker entry point (it can repair state).
type diagnostic struct {
	State       string `json:"state"`
	Scheduled   bool   `json:"scheduled"`
	Failed      bool   `json:"failed"`
	Preferences bool   `json:"preferences"`
	Mounts      string `json:"mounts"`
}

func diagnose() diagnostic {
	d := diagnostic{State: "invalid", Mounts: "deferred"}
	dir, err := workerDir()
	if err != nil {
		return d
	}
	_, err = loadPreferences(dir)
	d.Preferences = err == nil
	// Unlike withDriveLock, this probe must never create a lock or a directory.
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil && !os.IsNotExist(err) {
		return d
	}
	if err == nil {
		defer lock.Close()
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
			if err == syscall.EWOULDBLOCK {
				d.State = "busy"
			}
			return d
		}
	}
	// Mount activation writes a marker before attaching, and detach clears
	// it after unmount. Never report those transitions as orphaned sessions.
	d.Mounts = diagnoseMounts(dir)
	info, err := os.Lstat(filepath.Join(dir, "state.json"))
	if os.IsNotExist(err) {
		d.State = "missing"
		return d
	}
	if err != nil || !info.Mode().IsRegular() {
		return d
	}
	s, err := readState()
	if err != nil {
		return d
	}
	d.State = "ok"
	if s.Active != "" || s.ActiveRun != nil || s.ActiveID != "" {
		d.State = "interrupted"
	}
	d.Scheduled = s.scheduled()
	for _, job := range s.Jobs {
		if job.Failed != nil && *job.Failed || job.Blocked != nil && *job.Blocked {
			d.Failed = true
		}
	}
	return d
}

func diagnoseMounts(dir string) string {
	records, err := mountedFilesystems()
	if err != nil {
		return "unknown"
	}
	cache, err := sessions(dir)
	if err != nil {
		return "unknown"
	}
	return mountHealth(records, cache)
}

// Only inspect local records. A live session is not evidence of an empty
// upload queue or a working network connection.
func mountHealth(records []mountRecord, cache map[string]writeSession) string {
	status := "idle"
	live := make(map[string]bool)
	for _, r := range records {
		if !r.Owned {
			continue
		}
		if !uniqueMount(records, r.Path, r.Source) || live[r.Source] {
			return "unknown"
		}
		if !r.ReadOnly {
			if _, err := sessionFor(cache, r.Source); err != nil {
				return "unknown"
			}
		}
		live[r.Source] = true
		status = "mounted"
	}
	for _, s := range cache {
		if s.Token != "" && !live[s.Token] {
			return "recovery"
		}
	}
	return status
}
