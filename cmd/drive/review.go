package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
)

const versionArchive = "Omarchy Drive Versions"

func randomID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

func checkSettings(mode string, minutes int) error {
	if !slices.Contains([]string{"Backup", "Download", "Two-way", "Mirror"}, mode) ||
		!slices.Contains([]int{0, 15, 60, 1440}, minutes) {
		return errors.New("Unknown sync mode or schedule.")
	}
	if mode == "Mirror" && minutes != 0 {
		return errors.New("Mirrors require manual review.")
	}
	return nil
}

func checkPatterns(patterns []string) error {
	invalid := errors.New("Use up to 64 patterns, each 1–256 printable characters.")
	if len(patterns) > 64 {
		return invalid
	}
	for _, p := range patterns {
		if p == "" || utf8.RuneCountInString(p) > 256 || strings.IndexFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return invalid
		}
	}
	return nil
}

func (j *mapping) configure(patterns []string, versions bool) error {
	if err := checkPatterns(patterns); err != nil {
		return err
	}
	// Never compare a new filtered tree against listings from different rules.
	if j.Mode == "Two-way" && j.Ready && !slices.Equal(j.patterns(), patterns) {
		baseline, err := randomID()
		if err != nil {
			return err
		}
		j.Ready, j.Baseline = false, baseline
	}
	if patterns == nil {
		patterns = []string{}
	}
	j.Exclude, j.Versions = &patterns, &versions
	return nil
}

func (j *mapping) changeSettings(mode string, minutes int) error {
	if err := checkSettings(mode, minutes); err != nil {
		return err
	}
	if mode != j.Mode {
		j.Waiting, j.Ready, j.Blocked, j.Baseline = false, false, new(bool), ""
		// Prior two-way listings are invalid after any one-way interval.
		if mode == "Two-way" {
			baseline, err := randomID()
			if err != nil {
				return err
			}
			j.Baseline = baseline
		}
	}
	j.Mode, j.Minutes = mode, minutes
	return nil
}

func validRemotePath(path string) bool {
	for _, part := range strings.Split(path, "/") {
		if !safeComponent(part) {
			return false
		}
	}
	return true
}

func remoteOverlap(a, b string) bool {
	// Full Unicode case folding catches multi-rune equivalents such as ß and ss.
	fold := cases.Fold()
	left, right := fold.String(a)+"/", fold.String(b)+"/"
	return strings.HasPrefix(left, right) || strings.HasPrefix(right, left)
}

func identity(path string) ([]uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	return fileIdentity(info), nil
}

func fileIdentity(info os.FileInfo) []uint64 {
	stat := info.Sys().(*syscall.Stat_t)
	return []uint64{stat.Dev, stat.Ino}
}

func (s *workerState) checkFolders(j *mapping, adding bool) error {
	local, err := filepath.EvalSymlinks(j.Local)
	if err != nil {
		return err
	}
	if err := checkMountOverlap(local); err != nil {
		return err
	}
	if !adding && local != j.Local {
		return errors.New("Folder changed")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	info, err := os.Stat(local)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(home, local)
	if err != nil || !info.IsDir() || strings.HasPrefix(rel, ".") {
		return errors.New("Choose a non-hidden folder inside your home directory.")
	}
	if !slices.Equal(j.Identity, fileIdentity(info)) {
		return errors.New("Local folder replaced. Remove the mapping and create a new one.")
	}
	if !validRemotePath(j.Remote) {
		return errors.New("Choose a folder below the remote root.")
	}
	if remoteOverlap(j.Remote, versionArchive) {
		return errors.New("This Drive folder is reserved for version history.")
	}
	for _, other := range s.Jobs {
		if other.ID == j.ID {
			continue
		}
		if strings.HasPrefix(local+"/", other.Local+"/") || strings.HasPrefix(other.Local+"/", local+"/") ||
			j.Account.Name == other.Account.Name && remoteOverlap(j.Remote, other.Remote) {
			return errors.New("A folder overlaps an existing mapping.")
		}
	}
	j.Local = local
	return nil
}

var errStaleMapping = errors.New("Mapping changed. Open a fresh preview.")

// A retry refers to one specific failure. In particular, repeated preflight
// failures can leave the mapping identical while the latest attempt changes.
func (s *workerState) retryDraft(raw string) (mapping, *mapping, error) {
	var req struct {
		Job json.RawMessage `json:"job"`
		Log string          `json:"log"`
	}
	if decodeStrict([]byte(raw), &req) != nil || !runLogName.MatchString(req.Log) {
		return mapping{}, nil, errStaleMapping
	}
	original, err := decodeMapping(req.Job, false)
	if err != nil {
		return mapping{}, nil, err
	}
	j := s.find(original.ID)
	if j == nil || !j.Paused || j.Failed == nil || !*j.Failed || !reflect.DeepEqual(*j, original) {
		return mapping{}, nil, errStaleMapping
	}
	for _, raw := range s.History {
		var row []json.RawMessage
		var id, account string
		var meta runMetadata
		if json.Unmarshal(raw, &row) != nil || len(row) < 4 || json.Unmarshal(row[3], &id) != nil {
			break
		}
		if id != j.ID {
			continue
		}
		if len(row) == 6 && string(row[2]) == "false" && json.Unmarshal(row[4], &account) == nil && account == j.Account.Name &&
			json.Unmarshal(row[5], &meta) == nil && meta.Log == req.Log && meta.Mode == j.Mode && meta.Reason == j.Reason {
			return *j, j, nil
		}
		break
	}
	return mapping{}, nil, errStaleMapping
}

// Both preview and execution derive a draft under the lock. Never use a supplied
// snapshot as the authority for a reviewed run or mutate state during preview.
func (s *workerState) draft(action, raw string) (mapping, *mapping, error) {
	if action == "retry" {
		return s.retryDraft(raw)
	}
	if action == "add" {
		j, err := decodeMapping([]byte(raw), false)
		if err != nil {
			return j, nil, err
		}
		if _, err := hex.DecodeString(j.ID); err != nil || len(j.ID) != 32 || s.find(j.ID) != nil ||
			j.Ready || j.Waiting || j.Baseline != "" || j.Last != 0 {
			return j, nil, errors.New("Invalid new mapping")
		}
		err = j.configure(j.patterns(), j.keepVersions())
		return j, nil, err
	}
	var parts []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &parts); err != nil || len(parts) != 3 || string(parts[1]) == "null" || string(parts[2]) == "null" {
		return mapping{}, nil, errors.New("Invalid review arguments")
	}
	original, err := decodeMapping(parts[0], false)
	if err != nil {
		return mapping{}, nil, err
	}
	current := s.find(original.ID)
	if current == nil || !reflect.DeepEqual(*current, original) {
		return mapping{}, nil, errStaleMapping
	}
	j := *current
	switch action {
	case "run":
		var patterns []string
		var versions bool
		if json.Unmarshal(parts[1], &patterns) != nil || json.Unmarshal(parts[2], &versions) != nil {
			return j, nil, errors.New("Invalid protection settings")
		}
		err = j.configure(patterns, versions)
	case "settings":
		var mode string
		var minutes int
		if json.Unmarshal(parts[1], &mode) != nil || json.Unmarshal(parts[2], &minutes) != nil {
			return j, nil, errors.New("Unknown sync mode or schedule.")
		}
		err = j.changeSettings(mode, minutes)
	default:
		err = errors.New("Unknown review action")
	}
	return j, current, err
}
