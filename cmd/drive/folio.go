package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	errLinkLocal   = errors.New("Select one included, regular file in a mapped Google Drive folder.")
	errLinkRemote  = errors.New("Cannot verify a unique Google Drive file. Check the account, connection and remote path.")
	errLinkChanged = errors.New("The files differ or changed during lookup. Review both copies before sharing.")
	googleID       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	linkDigest     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Folio owns the clipboard. Never print command output or private paths on failure.
func folioLink(args []string) map[string]string {
	var id string
	err := withWorkerLock(func(s *workerState) error {
		if s.hasTransfer() {
			return errDriveBusy
		}
		if len(args) != 1 {
			return errLinkLocal
		}
		var err error
		id, err = s.googleFileID(args[0])
		return err
	})
	if err != nil {
		switch err {
		case errDriveBusy, errLinkLocal, errLinkChanged, errLinkRemote:
			return map[string]string{"error": err.Error()}
		default:
			return map[string]string{"error": "Cannot verify Drive state. Check Drive and try again."}
		}
	}
	return map[string]string{"copy": "https://drive.google.com/open?id=" + id, "notice": "Google Drive link copied. Access permissions unchanged."}
}

func (s *workerState) googleFileID(path string) (string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !utf8.ValidString(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return "", errLinkLocal
	}
	var job *mapping
	for _, j := range s.Jobs {
		if strings.HasPrefix(path, j.Local+"/") {
			if job != nil || j.Account.Type != "drive" {
				return "", errLinkLocal
			}
			job = j
		}
	}
	if job == nil || s.checkFolders(job, false) != nil {
		return "", errLinkLocal
	}
	prefix, err := require(job.Account)
	if err != nil || checkWritableConflict(job.Account) != nil {
		return "", errLinkRemote
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errLinkLocal
	}
	file, pinned, err := openUpload(path)
	if err != nil {
		return "", errLinkLocal
	}
	defer file.Close()
	if !os.SameFile(info, pinned) {
		return "", errLinkChanged
	}
	rel := strings.TrimPrefix(path, job.Local+"/")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	local, err := linkLookup(ctx, job.Local, rel, job.patterns(), false)
	if err != nil || local.Size != info.Size() || !linkDigest.MatchString(local.Hashes["sha256"]) {
		return "", errLinkLocal
	}
	// Only list metadata. `rclone link` can grant public access.
	remote, err := linkLookup(ctx, prefix, job.Remote+"/"+rel, nil, true)
	if err != nil || !linkDigest.MatchString(remote.Hashes["sha256"]) {
		return "", errLinkRemote
	}
	current, err := os.Lstat(path)
	if err != nil || uploadToken(path, current) != uploadToken(path, pinned) || s.checkFolders(job, false) != nil ||
		remote.Size != local.Size || remote.Hashes["sha256"] != local.Hashes["sha256"] {
		return "", errLinkChanged
	}
	return remote.ID, nil
}

type linkEntry struct {
	Path, ID string
	IsDir    bool
	Size     int64
	Hashes   map[string]string
}

// Start at the account root so duplicate parent names are visible too. Let
// rclone apply the mapping's exclusion rules relative to the local root.
func linkLookup(ctx context.Context, root, target string, exclude []string, remote bool) (linkEntry, error) {
	if !validRemotePath(target) || strings.IndexFunc(target, unicode.IsControl) >= 0 {
		return linkEntry{}, errLinkRemote
	}
	literal := strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`, `]`, `\]`, `{`, `\{`, `}`, `\}`).Replace(target)
	args := []string{"lsjson", root, "--recursive", "--max-depth", strconv.Itoa(strings.Count(target, "/") + 1),
		"--hash-type=SHA256", "--no-mimetype", "--no-modtime", "--drive-skip-shortcuts",
		"--copy-links=false", "--links=false", "--local-links=false", "--retries=1", "--low-level-retries=2"}
	for _, pattern := range exclude {
		args = append(args, "--filter=- "+pattern)
	}
	args = append(args, "--filter=+ /"+literal, "--filter=- **")
	cmd := exec.CommandContext(ctx, "rclone", args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return linkEntry{}, err
	}
	if err = cmd.Start(); err != nil {
		return linkEntry{}, err
	}
	out, err := io.ReadAll(io.LimitReader(pipe, versionListLimit+1))
	pipe.Close()
	var entries []linkEntry
	if cmd.Wait() != nil || err != nil || len(out) > versionListLimit || json.Unmarshal(out, &entries) != nil {
		return linkEntry{}, errLinkRemote
	}
	seen := make(map[string]linkEntry)
	for _, e := range entries {
		if _, duplicate := seen[e.Path]; duplicate || (remote && !googleID.MatchString(e.ID)) {
			return linkEntry{}, errLinkRemote
		}
		seen[e.Path] = e
	}
	for parent := filepath.Dir(target); parent != "."; parent = filepath.Dir(parent) {
		if !seen[parent].IsDir {
			return linkEntry{}, errLinkRemote
		}
	}
	entry, ok := seen[target]
	if !ok || entry.IsDir || entry.Size < 0 {
		return linkEntry{}, errLinkRemote
	}
	return entry, nil
}
