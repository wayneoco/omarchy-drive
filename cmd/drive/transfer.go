package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

func (j *mapping) remotePath() string {
	return j.Account.Name + ":" + j.Remote
}

func (j *mapping) withExclusions(args []string) []string {
	for _, pattern := range j.patterns() {
		args = append(args, "--exclude="+pattern)
	}
	return args
}

func (s *workerState) command(j *mapping, reviewed bool) ([]string, error) {
	local, remote := j.Local, j.remotePath()
	var args []string
	switch j.Mode {
	case "Two-way":
		baseline := j.Baseline
		if baseline == "" {
			baseline = j.ID
		}
		limit := "0"
		if reviewed {
			limit = "10"
		}
		args = []string{"bisync", local, remote, "--workdir", filepath.Join(s.dir, baseline),
			"--max-delete", limit, "--conflict-resolve", "none", "--conflict-loser", "num"}
		if j.initialMerge() {
			args = append(args, "--resync-mode", "newer")
		}
	case "Mirror":
		if !reviewed {
			return nil, errors.New("Mirror requires a reviewed preview")
		}
		args = []string{"sync", local, remote, "--max-delete", "10"}
	case "Download":
		args = []string{"copy", remote, local}
	case "Backup":
		args = []string{"copy", local, remote}
	default:
		return nil, errors.New("Unknown mode")
	}
	args = j.withExclusions(args)
	if j.keepVersions() {
		id, err := randomID()
		if err != nil {
			return nil, err
		}
		stamp := time.Now().UTC().Format("20060102T150405Z") + "-" + id[:8]
		here := filepath.Join(s.dir, "versions", j.ID, stamp)
		there := j.Account.Name + ":" + versionArchive + "/" + j.ID + "/" + stamp
		switch j.Mode {
		case "Two-way":
			args = append(args, "--backup-dir1", here, "--backup-dir2", there)
		case "Download":
			args = append(args, "--backup-dir", here)
		default:
			args = append(args, "--backup-dir", there)
		}
	}
	return args, nil
}

func preview(action string, args ...string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("Expected a single review payload")
	}
	var text string
	err := withWorkerLock(func(s *workerState) error {
		if s.hasTransfer() {
			return errors.New("Interrupted transfer. Review the affected folder before retrying.")
		}
		j, current, err := s.draft(action, args[0])
		if err != nil {
			return err
		}
		if err := s.checkNewSchedule(j, current); err != nil {
			return err
		}
		if err := checkWritableConflict(j.Account); err != nil {
			return err
		}
		if _, err := require(j.Account); err != nil {
			return err
		}
		if err := s.checkFolders(&j, action == "add"); err != nil {
			return err
		}
		command, err := s.command(&j, true)
		if err != nil {
			return err
		}
		text, err = dryRun(command)
		return err
	})
	return text, err
}

const mirrorDeleteLimit = "--max-delete threshold reached"
const bisyncDeleteLimit = "Safety abort: too many deletes"

func dryRun(args []string) (string, error) {
	const limit = 58000
	args = append(args, "--dry-run", "--color", "NEVER", "-v", "--retries", "1", "--low-level-retries", "2")
	cmd := exec.Command("rclone", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return "", err
	}
	buf, err := io.ReadAll(io.LimitReader(out, limit+1))
	if err != nil || len(buf) > limit {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if err != nil {
			return "", err
		}
		return "", errors.New("Too many results. Choose a smaller folder.")
	}
	text := strings.ToValidUTF8(string(buf), "�")
	if err := cmd.Wait(); err != nil {
		if strings.Contains(text, mirrorDeleteLimit) {
			return "", errors.New("Mirror would delete more than ten files. Compare both folders before retrying. No transfer started.")
		}
		if strings.Contains(text, "Safety abort:") {
			return "", errors.New("Rclone blocked this preview: too many deletions or every file changed. Check both folders and restore any missing files before retrying. No transfer started.")
		}
		if text == "" {
			return "", err
		}
		return "", errors.New(tailText(text, 1800))
	}
	return text, nil
}

func tailText(text string, limit int) string {
	r := []rune(text)
	return string(r[max(0, len(r)-limit):])
}

func (j *mapping) hasFiles(path string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	args := j.withExclusions([]string{"size", path, "--json", "--retries", "1"})
	raw, err := exec.CommandContext(ctx, "rclone", args...).Output()
	if err != nil {
		return false, err
	}
	var stats struct {
		Count *int64 `json:"count"`
	}
	if err := json.Unmarshal(raw, &stats); err != nil || stats.Count == nil || *stats.Count < 0 {
		return false, errors.New("Invalid rclone file count")
	}
	return *stats.Count > 0, nil
}

// Empty established trees may represent deletions; only new merges can wait.
func (s *workerState) prepareMerge(j *mapping, reviewed bool, started time.Time) (bool, error) {
	reason, message := "listing", "Cannot check both folders. Verify access and preview before retrying."
	local, err := j.hasFiles(j.Local)
	if err == nil {
		remote, err := j.hasFiles(j.remotePath())
		if err == nil {
			if !local && !remote {
				j.Ready, j.Waiting, j.Failed, j.Blocked = true, true, new(bool), new(bool)
				j.Last, j.Reason = time.Now().Unix(), ""
				return false, s.save()
			}
			if reviewed || !local || !remote {
				return true, nil
			}
			reason, message = "both", "Files appeared on both sides. Select the folder in Drive to preview the first merge."
		}
	}
	return false, s.preflightFailure(j, started, reason, message)
}

func (s *workerState) transfer(j *mapping, args []string, started time.Time, upload *os.File) error {
	run, log, err := s.openLog(j)
	if err != nil {
		return errors.Join(err, s.finish(j, nil, started, "transfer", ""))
	}
	defer log.Close()
	listener, err := net.ListenUnix("unixpacket", stopAddress(run.Log))
	if err != nil {
		_, _ = log.WriteString(err.Error() + "\n")
		return errors.Join(err, s.finish(j, run, started, "transfer", "Cannot set up transfer controls. Check Activity."))
	}
	defer listener.Close()
	s.Active, s.ActiveID, s.ActiveRun = j.Account.Name+":"+filepath.Base(j.Local), j.ID, run
	if err := s.save(); err != nil {
		_ = os.Remove(log.Name())
		return err
	}
	args = append(args, "--stats", "2s", "--stats-one-line", "--use-json-log", "--color", "NEVER", "-v", "--retries", "1")
	cmd := exec.Command("rclone", s.prefs.transferArgs(args)...)
	// Keep the same flock held if the worker dies before rclone exits. A
	// recovery request must not mistake an orphaned transfer for an idle one.
	cmd.ExtraFiles = []*os.File{s.lock}
	if upload != nil {
		cmd.ExtraFiles = append(cmd.ExtraFiles, upload)
	}
	stderr, err := cmd.StderrPipe()
	if err == nil {
		err = cmd.Start()
	}
	const failure = "Transfer failed. Check Activity before retrying."
	if err != nil {
		_, _ = log.WriteString(err.Error() + "\n")
		return errors.Join(err, s.finish(j, run, started, "transfer", failure))
	}
	twoWay := j.Mode == "Two-way"
	stopped := listenForStop(listener, cmd.Process, twoWay)
	blocked, readErr := s.captureProgress(stderr, log)
	if readErr != nil {
		if twoWay {
			_ = stderr.Close() // The pipe itself could not be drained.
		} else {
			_ = cmd.Process.Kill()
		}
	}
	waitErr := cmd.Wait()
	listener.Close()
	reason, message := "transfer", failure
	s.stopBatch = <-stopped
	if s.stopBatch && twoWay {
		j.Paused = true
		_, _ = log.WriteString("\nPause requested. Two-way sync was allowed to finish.\n")
	}
	if s.stopBatch && !twoWay {
		// Even a graceful exit may have applied only part of the transfer.
		reason, message = "cancelled", "Transfer stopped. Check both folders before retrying."
		_, _ = log.WriteString("\nStop requested by user. Changes already made were not rolled back.\n")
	} else if waitErr == nil && (twoWay || readErr == nil) {
		reason, message = "", "Transfer complete"
		if s.stopBatch {
			message = "Two-way sync complete. Mapping paused."
		}
	} else if blocked {
		reason, message = "deletions", "Deletion limit reached. Check both folders for changes before retrying."
	}
	if run.progressLost {
		s.stopBatch, j.Paused = true, true
		if reason == "" {
			message = "Two-way sync complete, but progress reporting failed. Mapping paused. Check storage before resuming."
		} else {
			message += " The progress log may be incomplete."
		}
		if info, err := log.Stat(); err == nil && info.Size()+int64(len(message)+2) <= runLogLimit {
			_, _ = log.WriteString("\n" + message + "\n")
		}
	}
	return errors.Join(s.finish(j, run, started, reason, message), readErr)
}

// rclone reports null ETA and can omit counters. Keep known zeros distinct.
type transferStats struct {
	Bytes       *int64   `json:"bytes,omitempty"`
	TotalBytes  *int64   `json:"totalBytes,omitempty"`
	Speed       *float64 `json:"speed,omitempty"`
	ETA         *float64 `json:"eta,omitempty"`
	Transfers   *int64   `json:"transfers,omitempty"`
	CurrentFile string   `json:"current_file,omitempty"`
	ActiveFiles int      `json:"active_files,omitempty"`
}

func parseLogLine(line string) (text, progress string, stats *transferStats) {
	var record struct {
		Time, Level, Object, Msg string
		Stats                    *struct {
			transferStats
			Transferring []struct{ Name string }
		}
	}
	text = line
	if json.Unmarshal([]byte(line), &record) == nil && (record.Msg != "" || record.Stats != nil) {
		line = strings.TrimRight(record.Msg, "\n")
		text = line
		if record.Object != "" {
			text = record.Object + ": " + text
		}
		if record.Level != "" {
			text = strings.ToUpper(record.Level) + ": " + text
		}
		if record.Time != "" {
			text = record.Time + " " + text
		}
		if record.Stats != nil {
			stats = &record.Stats.transferStats
			// Only show live names, never the last completed log object or
			// rclone's source/destination filesystem details.
			stats.CurrentFile, stats.ActiveFiles = "", 0
			for _, file := range record.Stats.Transferring {
				if file.Name == "" {
					continue
				}
				if stats.ActiveFiles == 0 {
					stats.CurrentFile = strings.Map(func(r rune) rune {
						if !unicode.IsPrint(r) {
							return ' '
						}
						return r
					}, tailText(filepath.Base(file.Name), 256))
				}
				stats.ActiveFiles++
			}
		}
	}
	if stats != nil || strings.Contains(line, " / ") && strings.Contains(line, "%") {
		progress = tailText(strings.TrimSpace(line), 160)
	}
	return text, progress, stats
}

const runLogLimit = 2_000_000

func (s *workerState) captureProgress(stderr io.Reader, log *os.File) (bool, error) {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(nil, runLogLimit)
	blocked, err := s.recordProgress(scanner, log)
	if err == nil || s.ActiveRun == nil || s.ActiveRun.Mode != "Two-way" {
		return blocked, err
	}
	// Interrupting bisync can invalidate its listings. Keep draining under
	// lock, but stop writing progress and discard incomplete totals.
	s.ActiveRun.progressLost = true
	s.Stats = nil
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), bisyncDeleteLimit) {
			blocked = true
		}
	}
	// An oversized line stops the scanner before the underlying pipe ends.
	_, err = io.Copy(io.Discard, stderr)
	return blocked, err
}

func (s *workerState) recordProgress(scanner *bufio.Scanner, log *os.File) (bool, error) {
	const limit = runLogLimit
	blocked, size := false, 0
	for scanner.Scan() {
		line, progress, stats := parseLogLine(strings.ToValidUTF8(scanner.Text(), "�"))
		if strings.Contains(line, bisyncDeleteLimit) || strings.Contains(line, mirrorDeleteLimit) {
			blocked = true
		}
		if len(line) >= limit {
			line = tailText(line, (limit-1)/4)
		}
		if size+len(line)+1 > limit {
			if _, err := log.Seek(0, io.SeekStart); err != nil {
				return blocked, err
			}
			if err := log.Truncate(0); err != nil {
				return blocked, err
			}
			size = 0
		}
		n, err := log.WriteString(line + "\n")
		if err != nil {
			return blocked, err
		}
		size += n
		if stats != nil || progress != "" {
			s.Progress, s.Stats = progress, stats
			if err := s.save(); err != nil {
				return blocked, err
			}
		}
	}
	return blocked, scanner.Err()
}
