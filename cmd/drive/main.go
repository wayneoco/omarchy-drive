package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

func main() {
	syscall.Umask(0077)
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Expected a Drive action")
		os.Exit(2)
	}
	if args[0] == "serve-mount" {
		if err := serveMount(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if args[0] == "rpc" {
		value, err := request(args[1:])
		if err != nil {
			value = map[string]string{"error": err.Error()}
		}
		if err := json.NewEncoder(os.Stdout).Encode(value); err != nil {
			os.Exit(1)
		}
		return
	}
	if err := worker(args[0], args[1:]...); err != nil {
		fmt.Fprintln(os.Stderr, err)
		switch {
		case errors.Is(err, errSharedTimer):
			notify(errSharedTimer.Error())
		case errors.Is(err, errUploadChanged):
			notify(errUploadChanged.Error())
		case errors.Is(err, errUploadPrivate):
			notify(errUploadPrivate.Error())
		default:
			notify("Drive operation stopped. Check the user journal.")
		}
		os.Exit(1)
	}
}

// The dialog can close as soon as the user manager accepts the transfer.
func startTransfer(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := []string{"--user", "--collect", "--quiet", "--expand-environment=no", "--", exe}
	return exec.Command("systemd-run", append(cmd, args...)...).Run()
}

func request(args []string) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("Missing request")
	}
	action, args := args[0], args[1:]
	switch action {
	case "mounts", "mount", "mount-write", "recover-mount", "open-mount", "unmount":
		return mountRequest(action, args)
	case "folio-link":
		return folioLink(args), nil
	case "doctor":
		if len(args) == 0 {
			return diagnose(), nil
		}
	case "state":
		return dialogState()
	case "interruption":
		if len(args) == 0 {
			return interruption("")
		}
	case "resolve-interruption":
		if len(args) == 1 && args[0] != "" {
			_, err := interruption(args[0])
			return nil, err
		}
	case "stop":
		if len(args) == 1 {
			return nil, requestStop(args[0])
		}
	case "preferences":
		dir, err := workerDir()
		if err != nil {
			return nil, err
		}
		return loadPreferences(dir)
	case "save-preferences":
		if len(args) == 1 {
			return nil, savePreferences(args[0])
		}
	case "about":
		return aboutInfo()
	case "check-update":
		return checkUpdate()
	case "versions", "preview-restore", "restore", "preview-cleanup", "cleanup":
		return versionRequest(action, args)
	case "folder":
		if len(args) == 1 {
			return folderURL(args[0])
		}
	case "accounts":
		return configured()
	case "quota", "list", "mkdir":
		return remoteQuery(action, args)
	case "log":
		if len(args) == 1 && safeComponent(args[0]) {
			return transferLog(args[0])
		}
	case "upload-source":
		if len(args) == 2 {
			return reviewUpload(args[0], args[1])
		}
	case "draft":
		if len(args) == 1 {
			j, err := newMapping(args[0])
			if err != nil {
				return nil, err
			}
			return forDialog(j), nil
		}
	case "preview":
		if len(args) == 2 {
			return preview(args[0], args[1])
		}
	case "switch", "pause", "resume", "remove":
		if len(args) == 1 {
			return nil, worker(action, args...)
		}
	case "start":
		if len(args) > 0 && slices.Contains([]string{"once", "settings", "run", "retry", "add"}, args[0]) {
			return nil, startTransfer(args)
		}
	}
	return nil, errors.New("Invalid Drive request")
}

func newMapping(raw string) (*mapping, error) {
	var j mapping
	if err := decodeStrict([]byte(raw), &j); err != nil {
		return nil, err
	}
	var err error
	j.Identity, err = identity(j.Local)
	if err != nil {
		return nil, err
	}
	j.ID, err = randomID()
	if err != nil {
		return nil, err
	}
	s, err := readState()
	if err != nil {
		return nil, err
	}
	if err = s.checkFolders(&j, true); err != nil {
		return nil, err
	}
	return &j, nil
}

// Resolve the saved mapping, not a caller-supplied URL or command.
func folderURL(id string) (string, error) {
	s, err := readState()
	if err != nil {
		return "", err
	}
	j := s.find(id)
	if j == nil {
		return "", errors.New("Mapping no longer exists. Reopen Drive.")
	}
	if err := s.checkFolders(j, false); err != nil {
		return "", errors.New("Cannot verify the local folder. Check its path and any mounted drives.")
	}
	return (&url.URL{Scheme: "file", Path: j.Local}).String(), nil
}

func transferLog(id string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(filepath.Join(home, ".local/state/omarchy-drive", id+".log"), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("This log is no longer available. Reopen Activity for recent transfers.")
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	tail, err := io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-24000), 24000))
	return string(tail), err
}

func remoteQuery(action string, args []string) (any, error) {
	var account Account
	if len(args) == 0 || json.Unmarshal([]byte(args[0]), &account) != nil {
		return nil, errors.New("Choose a remote first.")
	}
	prefix, err := require(account)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := []string{"--retries", "1", "--low-level-retries", "2"}
	switch action {
	case "quota":
		ctx, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		out, err := exec.CommandContext(ctx, "rclone", append(cmd, "about", prefix, "--json")...).Output()
		var quota struct {
			Total *uint64 `json:"total,omitempty"`
			Free  *uint64 `json:"free,omitempty"`
		}
		if err != nil || json.Unmarshal(out, &quota) != nil {
			return map[string]bool{"unavailable": true}, nil
		}
		return quota, nil
	case "mkdir":
		if len(args) != 2 || !validRemotePath(args[1]) {
			return nil, errors.New("Invalid folder name")
		}
		return nil, withWorkerLock(func(s *workerState) error {
			if s.hasTransfer() {
				return errors.New("Resolve the interrupted transfer before creating a folder.")
			}
			if err := checkWritableConflict(account); err != nil {
				return err
			}
			if err := exec.CommandContext(ctx, "rclone", append(cmd, "mkdir", prefix+args[1])...).Run(); err != nil {
				return errors.New("Cannot create remote folder. Check the name and permissions.")
			}
			return nil
		})
	}
	if len(args) != 3 || args[1] != "" && !validRemotePath(args[1]) {
		return nil, errors.New("Invalid remote folder")
	}
	cmd = append(cmd, "lsjson", prefix+args[1], "--no-modtime", "--no-mimetype")
	if args[2] == "dirs" {
		cmd = append(cmd, "--dirs-only")
	}
	ls := exec.CommandContext(ctx, "rclone", cmd...)
	pipe, err := ls.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := ls.Start(); err != nil {
		return nil, err
	}
	const limit = 2_000_000
	out, err := io.ReadAll(io.LimitReader(pipe, limit+1))
	pipe.Close()
	waitErr := ls.Wait()
	if len(out) > limit {
		return nil, errors.New("Listing too large. Choose a smaller folder.")
	}
	if err != nil || waitErr != nil || !json.Valid(out) {
		return nil, fmt.Errorf("Cannot list %s%s. Check connectivity and permissions.", prefix, args[1])
	}
	return json.RawMessage(out), nil
}
