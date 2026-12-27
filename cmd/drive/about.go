package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type driveManifest struct {
	Version string `json:"version"`
	Author  string `json:"author"`
}

func installedManifest() (driveManifest, error) {
	exe, err := os.Executable()
	if err != nil {
		return driveManifest{}, err
	}
	return readManifest(filepath.Dir(exe))
}

func readManifest(dir string) (driveManifest, error) {
	var m driveManifest
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, err
	}
	if json.Unmarshal(raw, &m) != nil || m.Version == "" || m.Author == "" {
		return m, errors.New("Invalid Drive manifest")
	}
	return m, nil
}

func aboutInfo() (any, error) {
	m, err := installedManifest()
	if err != nil {
		return nil, err
	}
	return map[string]string{"version": m.Version, "author": m.Author, "rclone": rcloneVersion()}, nil
}

func rcloneVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rclone", "version")
	// Keep this local: don't inherit rclone flags or load configured remotes.
	cmd.Env = []string{"RCLONE_CONFIG=/dev/null"}
	raw, err := cmd.Output()
	line, _, _ := strings.Cut(string(raw), "\n")
	if err != nil || strings.TrimSpace(line) == "" {
		return "Unavailable"
	}
	return strings.TrimSpace(line)
}

func checkUpdate() (any, error) {
	m, err := installedManifest()
	if err != nil {
		return nil, err
	}
	return latestRelease(m.Version, &http.Transport{DisableKeepAlives: true})
}

var stableVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func latestRelease(installed string, transport http.RoundTripper) (any, error) {
	current := stableVersion.FindStringSubmatch(installed)
	if current == nil {
		return nil, errors.New("Invalid installed Drive version")
	}
	client := http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get("https://api.github.com/repos/wayneoco/omarchy-drive/releases/latest")
	if err != nil {
		return nil, errors.New("Could not reach GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return map[string]any{"version": "", "available": false}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	const maxSize = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err != nil || len(raw) > maxSize || json.Unmarshal(raw, &release) != nil {
		return nil, errors.New("Invalid GitHub release response")
	}
	latest := stableVersion.FindStringSubmatch(release.Tag)
	if latest == nil {
		return nil, errors.New("Invalid Drive release version")
	}
	available := false
	// Compare decimal strings by length first, so even large components can't overflow.
	for i := 1; i <= 3; i++ {
		a, b := latest[i], current[i]
		if a != b {
			available = len(a) > len(b) || (len(a) == len(b) && a > b)
			break
		}
	}
	return map[string]any{"version": release.Tag, "available": available}, nil
}
