package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadManifest(t *testing.T) {
	dir := t.TempDir()
	if _, err := readManifest(dir); err == nil {
		t.Fatal("accepted missing manifest")
	}
	path := filepath.Join(dir, "manifest.json")
	for _, raw := range []string{`{`, `{"version":"1.2.3"}`, `{"author":"Example"}`} {
		testWrite(t, path, raw)
		if _, err := readManifest(dir); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	testWrite(t, path, `{"name":"Drive","version":"1.2.3","author":"Example"}`)
	m, err := readManifest(dir)
	mustTest(t, err)
	if m.Version != "1.2.3" || m.Author != "Example" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
}

func TestRcloneVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("RCLONE_CHECK", "true")
	if got := rcloneVersion(); got != "Unavailable" {
		t.Fatalf("missing rclone: %q", got)
	}
	mustTest(t, os.WriteFile(filepath.Join(dir, "rclone"), []byte(`#!/bin/sh
[ "$#" = 1 ] && [ "$1" = version ] || exit 1
[ -z "$RCLONE_CHECK" ] && [ "$RCLONE_CONFIG" = /dev/null ] || exit 1
printf 'rclone v1.70.0\r\n- os/version: test\n'
`), 0700))
	if got := rcloneVersion(); got != "rclone v1.70.0" {
		t.Fatalf("unexpected version: %q", got)
	}
}

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLatestRelease(t *testing.T) {
	for _, tc := range []struct {
		installed, tag string
		available      bool
	}{
		{"1.9.9", "v1.10.0", true},
		{"v1.0.8+local", "1.0.9+build.1", true},
		{"1.2.3", "v1.2.3+notes", false},
		{"2.0.0", "v1.99.99", false},
		{"9.0.0", "10.0.0", true},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			transport := releaseTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.String() != "https://api.github.com/repos/wayneoco/omarchy-drive/releases/latest" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Fatal("request carried credentials")
				}
				if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 10*time.Second {
					t.Fatal("request did not have a bounded deadline")
				}
				body := `{"tag_name":"` + tc.tag + `","name":"ignored"}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			got, err := latestRelease(tc.installed, transport)
			mustTest(t, err)
			checkJSON(t, got, testObject{"version": tc.tag, "available": tc.available})
		})
	}
}

func TestLatestReleaseInvalidInstalled(t *testing.T) {
	transport := releaseTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid installed version should not make a request")
		return nil, nil
	})
	if _, err := latestRelease("1.0", transport); err == nil {
		t.Fatal("accepted incomplete installed version")
	}
}

func TestLatestReleaseFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"offline", 0, ""},
		{"redirect", 302, ""},
		{"no release", 404, ""},
		{"rate limit", 403, ""},
		{"invalid JSON", 200, "{"},
		{"missing tag", 200, "{}"},
		{"prerelease", 200, `{"tag_name":"v2.0.0-rc.1"}`},
		{"leading zero", 200, `{"tag_name":"2.01.0"}`},
		{"invalid metadata", 200, `{"tag_name":"2.0.0+a..b"}`},
		{"oversized", 200, `{"tag_name":"2.0.0"}` + strings.Repeat(" ", 1<<20)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := releaseTransport(func(*http.Request) (*http.Response, error) {
				calls++
				if tc.status == 0 {
					return nil, errors.New("offline")
				}
				return &http.Response{
					StatusCode: tc.status,
					Header:     http.Header{"Location": {"https://example.invalid/"}},
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				}, nil
			})
			got, err := latestRelease("1.0.0", transport)
			if calls != 1 {
				t.Fatalf("got %d requests, want 1", calls)
			}
			if tc.status == 404 {
				mustTest(t, err)
				checkJSON(t, got, testObject{"version": "", "available": false})
			} else if err == nil {
				t.Fatalf("unexpected success: %v", got)
			}
		})
	}
}
