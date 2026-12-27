package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Persist the log identity before starting rclone, even for unmapped transfers.
type activeRun struct {
	Log  string `json:"log"`
	Mode string `json:"mode"`

	progressLost bool // In-memory only: notify even when successful runs are muted.
}

type runMetadata struct {
	activeRun
	Duration *int64 `json:"duration,omitempty"`
	Bytes    *int64 `json:"bytes,omitempty"`
	Files    *int64 `json:"files,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

var runLogName = regexp.MustCompile(`^run-[0-9a-f]{32}$`)

func (s *workerState) openLog(j *mapping) (*activeRun, *os.File, error) {
	id, err := randomID()
	if err != nil {
		return nil, nil, err
	}
	run := &activeRun{Log: "run-" + id, Mode: j.Mode}
	log, err := os.OpenFile(filepath.Join(s.dir, run.Log+".log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, nil, err
	}
	return run, log, nil
}

func historyLogs(raw json.RawMessage) (shared, perRun string) {
	var fields []json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) < 4 {
		return "", ""
	}
	_ = json.Unmarshal(fields[3], &shared)
	var run activeRun
	if len(fields) == 6 && json.Unmarshal(fields[5], &run) == nil && runLogName.MatchString(run.Log) {
		return shared, run.Log
	}
	return shared, ""
}

func (s *workerState) saveHistory(entry json.RawMessage) error {
	const keep = 30
	n := min(len(s.History), keep-1)
	old := s.History[n:]
	s.History = append([]json.RawMessage{entry}, s.History[:n]...)
	if err := s.save(); err != nil {
		return err
	}
	if len(old) == 0 {
		return nil
	}
	// Only retire generated logs explicitly evicted by this save. Never scan
	// the state directory or derive a deletion target from a legacy mapping ID.
	retired := make(map[string]bool)
	for _, raw := range old {
		if _, name := historyLogs(raw); name != "" {
			retired[name] = true
		}
	}
	for _, raw := range s.History {
		shared, name := historyLogs(raw)
		delete(retired, shared)
		delete(retired, name)
	}
	for name := range retired {
		path := filepath.Join(s.dir, name+".log")
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			_ = os.Remove(path)
		}
	}
	return nil
}

func (s *workerState) clearActive() {
	s.Active, s.ActiveID, s.Progress = "", "", ""
	s.ActiveRun, s.Stats = nil, nil
}

// The dashboard checks for an abandoned record only when opened. A live
// transfer holds the lock. Bind confirmation to the exact reviewed snapshot,
// including older records that have no per-attempt log identifier.
func interruption(expected string) (string, error) {
	var token string
	err := withWorkerLock(func(s *workerState) error {
		if s.hasTransfer() {
			raw, err := json.Marshal(s)
			if err != nil {
				return err
			}
			token = fmt.Sprintf("%x", sha256.Sum256(raw))
		}
		if expected == "" {
			return nil
		}
		if expected != token {
			return errors.New("Transfer changed. Reopen Drive to check its status.")
		}
		return s.interrupted()
	})
	return token, err
}

func (s *workerState) interrupted() error {
	j := s.find(s.ActiveID)
	if (s.ActiveID == "manual" && j != nil) || (s.ActiveID != "manual" && j == nil && len(s.Jobs) > 0) {
		return errors.New("Cannot identify the interrupted mapping. Preserve Drive state and check the transfer log before continuing.")
	}
	const message = "Interrupted transfer. Review the affected folder before retrying."
	run := s.ActiveRun
	if run != nil && runLogName.MatchString(run.Log) {
		if s.ActiveID == "manual" {
			account, title, _ := strings.Cut(s.Active, ":")
			j = &mapping{ID: "manual", Account: Account{Name: account}, Local: title, Mode: run.Mode}
		}
		if j != nil {
			return s.finish(j, run, time.Time{}, "interrupted", message)
		}
	}
	if j != nil {
		// A legacy shared log cannot be attributed to a specific attempt.
		return s.preflightFailure(j, time.Time{}, "interrupted", message)
	}
	s.clearActive()
	if err := s.save(); err != nil {
		return err
	}
	notify(message)
	return nil
}

func (s *workerState) preflightFailure(j *mapping, started time.Time, reason, message string) error {
	run, log, err := s.openLog(j)
	if err == nil {
		_, err = log.WriteString(message + "\n")
		err = errors.Join(err, log.Close())
	}
	// Failure to create a log must not prevent pausing the mapping.
	return errors.Join(err, s.finish(j, run, started, reason, message))
}

func (s *workerState) finish(j *mapping, run *activeRun, started time.Time, reason, message string) error {
	now := time.Now()
	// Failed checks, interruptions and user stops never advance the schedule.
	if run != nil && reason != "local" && reason != "remote" && reason != "interrupted" && reason != "cancelled" {
		j.Last = now.Unix()
	}
	failed, blocked := reason != "", reason == "deletions"
	j.Failed, j.Blocked, j.Reason = &failed, &blocked, reason
	if failed {
		j.Paused = true
	} else {
		j.Waiting, j.Ready, j.LastSuccess = false, true, j.Last
	}
	stats := s.Stats
	s.clearActive()
	if run == nil {
		return s.save()
	}
	meta := runMetadata{activeRun: *run, Reason: reason}
	if !started.IsZero() {
		duration := int64(now.Sub(started) / time.Second)
		meta.Duration = &duration
	}
	if stats != nil {
		meta.Bytes, meta.Files = stats.Bytes, stats.Transfers
	}
	entry, err := json.Marshal([]any{now.Unix(), filepath.Base(j.Local), !failed, j.ID, j.Account.Name, meta})
	if err != nil {
		return err
	}
	if err := s.saveHistory(entry); err != nil {
		return err
	}
	if failed || run.progressLost || s.prefs.Notifications == "all" || (s.prefs.Notifications == "manual" && !s.scheduledRun) {
		notify(message)
	}
	return nil
}
