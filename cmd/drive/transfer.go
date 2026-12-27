package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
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
		if s.Active != "" {
			return errors.New("Interrupted transfer. Review the affected folder before retrying.")
		}
		j, _, err := s.draft(action, args[0])
		if err != nil {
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
func (s *workerState) prepareMerge(j *mapping, reviewed bool) (bool, error) {
	reason := "Cannot check both folders. Verify access and preview before retrying."
	local, err := j.hasFiles(j.Local)
	if err == nil {
		remote, err := j.hasFiles(j.remotePath())
		if err == nil {
			if !local && !remote {
				j.Ready, j.Waiting, j.Failed, j.Blocked = true, true, new(bool), new(bool)
				j.Last = time.Now().Unix()
				return false, s.save()
			}
			if reviewed || !local || !remote {
				return true, nil
			}
			reason = "Files appeared on both sides. Select the folder in Drive to preview the first merge."
		}
	}
	log, err := s.openLog(j)
	if err != nil {
		return false, err
	}
	_, err = log.WriteString(reason + "\n")
	_ = log.Close()
	if err != nil {
		return false, err
	}
	return false, s.finish(j, false, reason)
}

func (s *workerState) openLog(j *mapping) (*os.File, error) {
	return os.OpenFile(filepath.Join(s.dir, j.ID+".log"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0600)
}

func (s *workerState) finish(j *mapping, ok bool, message string) error {
	s.Active, s.ActiveID, s.Progress = "", "", ""
	j.Last = time.Now().Unix()
	failed := !ok
	j.Failed = &failed
	if ok {
		j.Waiting, j.Ready = false, true
	} else {
		j.Paused = true
	}
	entry, err := json.Marshal([]any{j.Last, filepath.Base(j.Local), ok, j.ID, j.Account.Name})
	if err != nil {
		return err
	}
	s.History = append([]json.RawMessage{entry}, s.History[:min(len(s.History), 29)]...)
	if err := s.save(); err != nil {
		return err
	}
	notify(message)
	return nil
}

func (s *workerState) transfer(j *mapping, args []string) error {
	s.Active, s.ActiveID = j.Account.Name+":"+filepath.Base(j.Local), j.ID
	if err := s.save(); err != nil {
		return err
	}
	log, err := s.openLog(j)
	if err != nil {
		return err
	}
	defer log.Close()
	args = append(args, "--stats", "2s", "--stats-one-line", "-v", "--retries", "1")
	cmd := exec.Command("rclone", args...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	blocked, readErr := s.captureProgress(stderr, log)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	ok := cmd.Wait() == nil && readErr == nil
	blocked = blocked && !ok
	j.Blocked = &blocked
	message := "Transfer failed. Check Activity before retrying."
	if blocked {
		message = "Deletion blocked. Select the folder in Drive → Preview & run to review."
	} else if ok {
		message = "Transfer complete"
	}
	return errors.Join(s.finish(j, ok, message), readErr)
}

func (s *workerState) captureProgress(stderr io.Reader, log *os.File) (bool, error) {
	const limit = 2_000_000
	blocked, size := false, 0
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(nil, limit)
	for scanner.Scan() {
		line := strings.ToValidUTF8(scanner.Text(), "�")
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
		if strings.Contains(line, "Safety abort: too many deletes") {
			blocked = true
		}
		if strings.Contains(line, " / ") && strings.Contains(line, "%") {
			s.Progress = tailText(strings.TrimSpace(line), 160)
			if err := s.save(); err != nil {
				return blocked, err
			}
		}
	}
	return blocked, scanner.Err()
}
