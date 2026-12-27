package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// Keep optional per-user settings out of the mapping and bisync state.
type preferences struct {
	Upload        int    `json:"upload"`
	Download      int    `json:"download"`
	Notifications string `json:"notifications"`
}

func parsePreferences(raw []byte) (preferences, error) {
	// Require both values explicitly: a missing limit must not silently clear it.
	var fields struct {
		Upload        *int   `json:"upload"`
		Download      *int   `json:"download"`
		Notifications string `json:"notifications"`
	}
	const maxKiB = 1048576
	if decodeStrict(raw, &fields) != nil || fields.Upload == nil || fields.Download == nil ||
		*fields.Upload < 0 || *fields.Upload > maxKiB || *fields.Download < 0 || *fields.Download > maxKiB {
		return preferences{}, errors.New("Use whole numbers from 0 to 1048576 KiB/s.")
	}
	switch fields.Notifications {
	case "all", "manual", "issues":
		return preferences{*fields.Upload, *fields.Download, fields.Notifications}, nil
	default:
		return preferences{}, errors.New("Choose a notification preference.")
	}
}

func loadPreferences(dir string) (preferences, error) {
	f, err := os.OpenFile(filepath.Join(dir, "preferences.json"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return preferences{Notifications: "all"}, nil
	}
	if err != nil {
		return preferences{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return preferences{}, errors.New("Invalid Drive preferences file.")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return preferences{}, err
	}
	p, err := parsePreferences(raw)
	if err != nil {
		return preferences{}, fmt.Errorf("Check ~/.local/state/omarchy-drive/preferences.json: %w", err)
	}
	return p, nil
}

func savePreferences(raw string) error {
	p, err := parsePreferences([]byte(raw))
	if err != nil {
		return err
	}
	return withWorkerLock(func(s *workerState) error {
		if s.hasTransfer() {
			return errors.New("Resolve the interrupted transfer before changing preferences.")
		}
		return saveJSON(s.dir, "preferences", p)
	})
}

func (p preferences) transferArgs(args []string) []string {
	if p.Upload == 0 && p.Download == 0 {
		return args
	} // Preserve rclone defaults and environment.
	limit := func(kib int) string {
		if kib == 0 {
			return "off"
		}
		return fmt.Sprintf("%dK", kib)
	}
	return append(args, "--bwlimit", limit(p.Upload)+":"+limit(p.Download))
}
