package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
)

func notify(message string) {
	_ = exec.Command("notify-send", "Drive", message).Run()
}

func setTimer(enabled bool) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	return exec.Command("systemctl", "--user", action, "--now", "omarchy-drive.timer").Run()
}

var errSharedTimer = errors.New("Cannot confirm the shared sync timer is enabled and active. Review schedules on all accounts and run ./install.sh --doctor before retrying.")

// Uninstall preserves schedules but disables their shared timer. Adding a
// schedule must never restart older jobs, even on a different account.
func (s *workerState) checkNewSchedule(draft mapping, current *mapping) error {
	if draft.Minutes == 0 || (current != nil && current.Minutes != 0) || !s.scheduled() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, check := range []string{"is-enabled", "is-active"} {
		if exec.CommandContext(ctx, "systemctl", "--user", check, "--quiet", "omarchy-drive.timer").Run() != nil {
			return errSharedTimer
		}
	}
	return nil
}

func worker(action string, args ...string) error {
	err := withWorkerLock(func(s *workerState) error {
		if s.hasTransfer() {
			// A timer tick or batch still records the interruption instead of
			// running jobs. Never acknowledge an unrelated edit as successful.
			if action == "due" || action == "all" {
				return s.interrupted()
			}
			return errors.New("Transfer interrupted. Reopen Drive and choose Review before continuing.")
		}
		switch action {
		case "due", "all", "once", "add", "run", "retry", "settings":
			prefs, err := loadPreferences(s.dir)
			if err != nil {
				return err
			}
			s.prefs, s.scheduledRun = prefs, action == "due"
		}
		return s.dispatch(action, args)
	})
	if errors.Is(err, errDriveBusy) {
		if action != "due" {
			notify(errDriveBusy.Error())
		}
		return nil
	}
	if errors.Is(err, errStaleMapping) {
		notify(errStaleMapping.Error())
		return nil
	}
	return err
}

func (s *workerState) dispatch(action string, args []string) error {
	switch action {
	case "init":
		if s.Account == nil {
			accounts, err := configured()
			if err != nil {
				return err
			}
			s.Account = defaultAccount(accounts)
		}
		return s.save()
	case "all", "due":
		selected := s.Account
		if action == "all" && len(args) != 0 {
			var account Account
			if err := decodeStrict([]byte(args[0]), &account); err != nil {
				return err
			}
			selected = &account
		}
		for _, j := range s.Jobs {
			if j.Paused || !j.Ready || j.Mode == "Mirror" {
				continue
			}
			if action == "all" && (selected == nil || j.Account != *selected) {
				continue
			}
			if action == "due" && (j.Minutes == 0 || time.Now().Unix()-j.Last < int64(j.Minutes)*60) {
				continue
			}
			if err := checkWritableConflict(j.Account); err != nil {
				if action == "due" {
					continue // Leave this job due and run unrelated accounts.
				}
				return err
			}
			if err := s.runMapping(j, false); err != nil || s.stopBatch {
				return err
			}
		}
		return nil
	case "once":
		upload := len(args) == 5 && args[0] == "Upload"
		download := len(args) == 4 && args[0] == "Download"
		if (!upload && !download) || !filepath.IsAbs(args[1]) || args[2] != "" && !validRemotePath(args[2]) {
			return errors.New("Invalid one-time transfer")
		}
		if err := checkMountOverlap(args[1]); err != nil {
			return err
		}
		manual := &mapping{ID: "manual", Local: args[1], Mode: args[0]}
		if err := decodeStrict([]byte(args[3]), &manual.Account); err != nil {
			return err
		}
		if err := checkWritableConflict(manual.Account); err != nil {
			return err
		}
		started := time.Now()
		prefix, err := require(manual.Account)
		if err != nil {
			if !manual.Account.valid() {
				return err
			}
			return errors.Join(err, s.preflightFailure(manual, started, "remote", "Cannot verify the configured remote."))
		}
		if upload {
			return s.upload(manual, prefix, args[2], args[4])
		}
		return s.transfer(manual, []string{"copy", prefix + args[2], manual.Local, "--ignore-existing"}, started, nil)
	}
	if len(args) != 1 {
		return errors.New("Invalid worker arguments")
	}
	switch action {
	case "switch":
		var account Account
		if err := decodeStrict([]byte(args[0]), &account); err != nil {
			return err
		}
		accounts, err := configured()
		if err != nil {
			return err
		}
		if !slices.Contains(accounts, account) && !slices.ContainsFunc(s.Jobs, func(j *mapping) bool { return j.Account == account }) {
			return errors.New("Unknown remote")
		}
		s.Account = &account
		return s.save()
	case "pause", "resume", "remove":
		j := s.find(args[0])
		if j == nil {
			return errors.New("This mapping no longer exists. Reopen the Drive menu.")
		}
		if action == "remove" {
			s.Jobs = slices.DeleteFunc(s.Jobs, func(other *mapping) bool { return other == j })
		} else {
			if action == "resume" && j.Failed != nil && *j.Failed {
				notify("Preview and run successfully before resuming.")
				return nil
			}
			if action == "resume" && j.Mode == "Backup" && j.Minutes > 0 {
				if err := checkWritableConflict(j.Account); err != nil {
					return err
				}
			}
			j.Paused = action == "pause"
		}
		if err := s.save(); err != nil {
			return err
		}
		if action == "remove" && !s.scheduled() {
			return setTimer(false)
		}
		return nil
	case "add", "run", "retry", "settings":
		return s.applyReview(action, args[0])
	default:
		return errors.New("Unknown action")
	}
}

func (s *workerState) applyReview(action, raw string) error {
	draft, current, err := s.draft(action, raw)
	if err != nil {
		return err
	}
	// A mode change runs immediately. Reject an unsafe execution environment
	// before replacing the baseline or changing the timer, not just at transfer.
	if action == "settings" && draft.Mode != current.Mode {
		if err := checkRcloneEnv(); err != nil {
			return err
		}
	}
	// A newly scheduled Backup could overwrite cloud edits on the first
	// timer tick after unmount. Require a deliberate schedule change later.
	if action != "settings" || draft.Mode != current.Mode || (draft.Mode == "Backup" && draft.Minutes > 0 && !draft.Paused) {
		if err := checkWritableConflict(draft.Account); err != nil {
			return err
		}
	}
	if action == "retry" {
		return s.runMapping(current, true)
	}
	if action == "add" {
		if draft.LastSuccess != 0 || draft.Reason != "" {
			return errors.New("Invalid new mapping")
		}
		if _, err := require(draft.Account); err != nil {
			return err
		}
		if err := s.checkFolders(&draft, true); err != nil {
			return err
		}
	}
	if err := s.checkNewSchedule(draft, current); err != nil {
		return err
	}
	enable := draft.Minutes != 0 && !s.scheduled()
	var original mapping
	if current == nil {
		current = &draft
		s.Jobs = append(s.Jobs, current)
	} else {
		original = *current
		*current = draft
	}
	// Do not publish a changed mode or reset a baseline until systemd has
	// accepted the timer change. The worker lock excludes concurrent ticks.
	disable := action == "settings" && original.Minutes != 0 && !s.scheduled()
	if enable || disable {
		if err := setTimer(enable); err != nil {
			return errors.Join(errors.New("Settings not saved. Check the sync timer with ./install.sh --doctor before retrying."), err)
		}
	}
	if action != "run" {
		if err := s.save(); err != nil {
			if enable || disable {
				return errors.Join(errors.New("Timer changed but settings were not saved. Run ./install.sh --doctor."), err)
			}
			return err
		}
	}
	if action == "settings" {
		if original.Mode == current.Mode {
			if s.prefs.Notifications != "issues" {
				notify("Sync schedule saved.")
			}
			return nil
		}
	}
	return s.runMapping(current, true)
}

func (s *workerState) runMapping(j *mapping, reviewed bool) error {
	started := time.Now()
	if err := s.checkFolders(j, false); err != nil {
		return s.preflightFailure(j, started, "local", "Local folder missing or replaced. Mapping paused.")
	}
	if _, err := require(j.Account); err != nil {
		return s.preflightFailure(j, started, "remote", "Cannot verify the configured remote. Mapping paused.")
	}
	if j.initialMerge() {
		proceed, err := s.prepareMerge(j, reviewed, started)
		if err != nil || !proceed {
			return err
		}
	}
	args, err := s.command(j, reviewed)
	if err != nil {
		return err
	}
	return s.transfer(j, args, started, nil)
}
