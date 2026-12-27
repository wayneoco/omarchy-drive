package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type workerState struct {
	dir          string
	lock         *os.File // borrowed for the duration of withWorkerLock
	prefs        preferences
	scheduledRun bool
	stopBatch    bool
	Account      *Account          `json:"account"`
	Jobs         []*mapping        `json:"jobs"`
	History      []json.RawMessage `json:"history"`
	Active       string            `json:"active,omitempty"`
	ActiveID     string            `json:"active_id,omitempty"`
	Progress     string            `json:"progress,omitempty"`
	Stats        *transferStats    `json:"stats,omitempty"`
	ActiveRun    *activeRun        `json:"active_run,omitempty"`
}

// Keep absent optional fields distinct from explicit false/[] in review snapshots.
type mapping struct {
	ID          string    `json:"id"`
	Account     Account   `json:"account"`
	Local       string    `json:"local"`
	Remote      string    `json:"remote"`
	Identity    []uint64  `json:"identity"`
	Mode        string    `json:"mode"`
	Minutes     int       `json:"minutes"`
	Last        int64     `json:"last"`
	LastSuccess int64     `json:"last_success,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	Paused      bool      `json:"paused"`
	Ready       bool      `json:"ready"`
	Waiting     bool      `json:"waiting,omitempty"`
	Baseline    string    `json:"baseline,omitempty"`
	Failed      *bool     `json:"failed,omitempty"`
	Blocked     *bool     `json:"blocked,omitempty"`
	Versions    *bool     `json:"versions,omitempty"`
	Exclude     *[]string `json:"exclude,omitempty"`
}

func (j *mapping) patterns() []string {
	if j.Exclude == nil {
		return nil
	}
	return *j.Exclude
}

func (j *mapping) keepVersions() bool {
	return j.Versions != nil && *j.Versions
}

func (j *mapping) initialMerge() bool {
	return j.Mode == "Two-way" && (!j.Ready || j.Waiting)
}

func (s *workerState) find(id string) *mapping {
	for _, j := range s.Jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func (s *workerState) scheduled() bool {
	for _, j := range s.Jobs {
		if j.Minutes != 0 {
			return true
		}
	}
	return false
}

func decodeStrict(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw[dec.InputOffset():])) > 0 {
		return errors.New("Unexpected data after JSON value")
	}
	return nil
}

// Only state loaded from disk may omit the account, not a new mapping or review.
func decodeMapping(raw []byte, legacy bool) (mapping, error) {
	var j mapping
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return j, err
	}
	for _, key := range []string{"id", "local", "remote", "identity", "mode", "minutes", "last", "paused", "ready"} {
		if fields[key] == nil {
			return j, fmt.Errorf("Missing mapping field: %s", key)
		}
	}
	for key, value := range fields {
		if string(value) == "null" {
			return j, fmt.Errorf("Invalid mapping field: %s", key)
		}
	}
	if legacy && fields["account"] == nil {
		j.Account = legacyAccount
	}
	if err := decodeStrict(raw, &j); err != nil {
		return j, err
	}
	if !j.Account.valid() || len(j.Identity) != 2 || !safeComponent(j.ID) || j.Baseline != "" && !safeComponent(j.Baseline) {
		return j, errors.New("Invalid mapping identity")
	}
	if j.LastSuccess < 0 {
		return j, errors.New("Invalid last success")
	}
	switch j.Reason {
	case "":
	case "local", "remote", "interrupted", "cancelled", "deletions", "both", "listing", "transfer":
		if j.Failed == nil || !*j.Failed {
			return j, errors.New("Failure reason without a failed mapping")
		}
	default:
		return j, errors.New("Invalid failure reason")
	}
	if err := checkSettings(j.Mode, j.Minutes); err != nil {
		return j, err
	}
	return j, checkPatterns(j.patterns())
}

func safeComponent(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

var errDriveBusy = errors.New("Drive is busy. Try again after the current transfer.")

func workerDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local/state/omarchy-drive"), nil
}

func (s *workerState) hasTransfer() bool {
	return s.Active != "" || s.ActiveID != "" || s.ActiveRun != nil
}

func withWorkerLock(fn func(*workerState) error) error {
	return withLockFile(func(lock *os.File) error {
		s, err := readState()
		if err != nil {
			return err
		}
		s.lock = lock
		return fn(s)
	})
}

// Releasing an existing read-only mount must remain possible even if mapping
// state is unreadable. Keep it serialized with transfers and installation.
func withDriveLock(fn func() error) error {
	return withLockFile(func(*os.File) error { return fn() })
}

func withLockFile(fn func(*os.File) error) error {
	dir, err := workerDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return errDriveBusy
		}
		return err
	}
	return fn(lock)
}

func readState() (*workerState, error) {
	dir, err := workerDir()
	if err != nil {
		return nil, err
	}
	s := &workerState{dir: dir, Jobs: []*mapping{}, History: []json.RawMessage{}}
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var state struct {
		*workerState
		Account json.RawMessage   `json:"account"`
		Jobs    []json.RawMessage `json:"jobs"`
	}
	state.workerState = s
	if err := decodeStrict(raw, &state); err != nil {
		return nil, err
	}
	if state.Account == nil {
		s.Account = &legacyAccount
	} else if err := decodeStrict(state.Account, &s.Account); err != nil {
		return nil, err
	}
	if state.Jobs == nil || s.History == nil {
		return nil, errors.New("Invalid Drive state")
	}
	for _, rawJob := range state.Jobs {
		j, err := decodeMapping(rawJob, true)
		if err != nil {
			return nil, err
		}
		if s.find(j.ID) != nil {
			return nil, errors.New("Duplicate mapping ID")
		}
		s.Jobs = append(s.Jobs, &j)
	}
	return s, nil
}

func (s *workerState) save() error {
	return saveJSON(s.dir, "state", s)
}

func saveJSON(dir, name string, value any) error {
	f, err := os.CreateTemp(dir, name+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name+".json"))
}
