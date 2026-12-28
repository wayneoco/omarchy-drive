package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFirstSessionPublication(t *testing.T) {
	f := newDriveFixture(t)
	s := writeSession{
		Account: Account{Name: "firsttest", Type: "alias"}, Config: os.Getenv("RCLONE_CONFIG"),
		Token: writePrefix() + firstID, CacheMax: 5, Reserve: 2, Binding: cacheKey("fixture"),
	}
	path := cacheDir(f.base, s.Name)
	mustTest(t, os.Mkdir(filepath.Dir(path), 0700))
	// Simulate death before rename, both during and after marker creation.
	partial, err := os.MkdirTemp(f.base, ".write-cache-init-*")
	mustTest(t, err)
	testWrite(t, partial+"/session-123.tmp", "partial")
	complete, err := os.MkdirTemp(f.base, ".write-cache-init-*")
	mustTest(t, err)
	mustTest(t, saveJSON(complete, "session", s))
	cache, err := sessions(f.base)
	mustTest(t, err)
	if len(cache) != 0 {
		t.Fatal("unpublished markers treated as active sessions")
	}
	mustTest(t, checkWritableConflict(s.Account))
	s.Token = writePrefix() + secondID
	mustTest(t, createSession(f.base, s))
	got, err := readSession(path)
	mustTest(t, err)
	if got != s || checkWritableConflict(s.Account) == nil {
		t.Fatal("published marker must immediately block conflicting operations")
	}
	checkFile(t, partial+"/session-123.tmp", "partial")
	if _, err := os.Stat(complete + "/session.json"); err != nil {
		t.Fatal(err)
	}
}

func TestFirstSessionNeverReplacesCache(t *testing.T) {
	for _, kind := range []string{"empty", "unmarked", "pending", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			f := newDriveFixture(t)
			path := cacheDir(f.base, "firsttest")
			mustTest(t, os.Mkdir(filepath.Dir(path), 0700))
			switch kind {
			case "empty":
				mustTest(t, os.Mkdir(path, 0700))
			case "unmarked":
				mustTest(t, os.MkdirAll(path+"/vfs", 0700))
				testWrite(t, path+"/vfs/edit", "preserve")
			case "pending":
				markFirstRemotePending(t, f)
			case "symlink":
				mustTest(t, os.Symlink(f.local, path))
			}
			before, err := os.Lstat(path)
			mustTest(t, err)
			s := writeSession{Account: Account{Name: "firsttest", Type: "alias"}, Config: os.Getenv("RCLONE_CONFIG"),
				Token: writePrefix() + secondID, CacheMax: 5, Reserve: 2, Binding: cacheKey("fixture")}
			if createSession(f.base, s) == nil {
				t.Fatal("replaced an existing cache")
			}
			after, err := os.Lstat(path)
			mustTest(t, err)
			if !os.SameFile(before, after) || checkWritableConflict(s.Account) == nil {
				t.Fatal("lost cache identity or conflict protection")
			}
			if kind == "pending" {
				old, err := readSession(path)
				mustTest(t, err)
				checkJSON(t, old.Token, writePrefix()+firstID)
			} else {
				checkMissing(t, path+"/session.json")
			}
			if kind == "unmarked" {
				checkFile(t, path+"/vfs/edit", "preserve")
			}
			left, err := filepath.Glob(f.base + "/.write-cache-init-*")
			mustTest(t, err)
			if len(left) != 0 {
				t.Fatal("ordinary publication failure left staging files")
			}
		})
	}
}
