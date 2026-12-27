package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteRequestValidation(t *testing.T) {
	f := newDriveFixture(t)
	raw := cliJSON(f.first)
	for _, args := range [][]string{
		{"mount-write", raw, ""}, {"mount-write", raw, "", "0", "2"}, {"mount-write", raw, "", "5", "-1"},
		{"mount-write", raw, "", "1025", "1"}, {"mount-write", raw, "", "5", "1G"}, {"mount-write", raw, "stale", "1", "1"},
		{"recover-mount", raw, "", "1", "1"}, {"mount", raw, "", "5", "2"},
	} {
		if _, err := request(args); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	checkMissing(t, filepath.Join(f.base, "write-cache"))
	if _, _, err := parseLimits([]string{"1", "1024"}); err != nil {
		t.Fatal(err)
	}
}

func TestScheduledBackupBlocksWritable(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"], job["versions"], job["minutes"], job["last"] = true, false, 15, 0
	f.seed(job)
	before := f.snapshot()
	testWrite(t, f.local+"/edit", "local")
	testWrite(t, f.remote+"/edit", "cloud")
	s, err := readState()
	mustTest(t, err)
	if err := checkWriteSchedules(s, "firsttest"); err == nil {
		t.Fatal("overdue backup allowed")
	}
	mustTest(t, checkWriteSchedules(s, "secondtest"))
	checkJSON(t, f.snapshot(), before)
	job["paused"] = true
	f.seed(job)
	s, err = readState()
	mustTest(t, err)
	mustTest(t, checkWriteSchedules(s, "firsttest"))
	markFirstRemotePending(t, f)
	if worker("resume", firstID) == nil {
		t.Fatal("resumed before writable recovery")
	}
	f.do("due")
	data, err := os.ReadFile(f.remote + "/edit")
	mustTest(t, err)
	checkJSON(t, string(data), "cloud")
}

func TestWriteRecoveryIdentity(t *testing.T) {
	f := newDriveFixture(t)
	markFirstRemotePending(t, f)
	token := writePrefix() + firstID
	rows, err := listMounts()
	mustTest(t, err)
	found := false
	for _, r := range rows {
		if r.Name == "firsttest" {
			found = r.Recovery && r.Token == token && r.CacheMax == 10 && r.Reserve == 1
		}
	}
	if !found {
		t.Fatal("missing recovery obligation")
	}
	for _, action := range []string{"mount", "mount-write", "mkdir"} {
		args := []string{action, cliJSON(f.first), ""}
		if action == "mount-write" {
			args = append(args, "1", "2")
		}
		if action == "mkdir" {
			args[2] = "held"
		}
		if _, err := request(args); err == nil {
			t.Fatalf("allowed %s before recovery", action)
		}
	}
	checkMissing(t, filepath.Join(f.remote, "held"))
	all, err := sessions(f.base)
	mustTest(t, err)
	w, err := sessionFor(all, token)
	mustTest(t, err)
	if _, err := sessionFor(all, writePrefix()+secondID); err == nil {
		t.Fatal("stale token")
	}
	if _, err := writableArgs(f.base, w.Account, token); err == nil {
		t.Fatal("changed binding accepted")
	}
	path := cacheDir(f.base, w.Name)
	w.Token = ""
	mustTest(t, saveJSON(path, "session", w))
	mustTest(t, checkWritableConflict(w.Account))
	mustTest(t, os.Chmod(path, 0755))
	if err := checkWritableConflict(w.Account); err == nil {
		t.Fatal("shared cache")
	}
	mustTest(t, os.Chmod(path, 0700))
	mustTest(t, os.Rename(path, path+"-old"))
	mustTest(t, os.Symlink(path+"-old", path))
	if _, err := readSession(path); err == nil {
		t.Fatal("cache link")
	}
}

func TestWriteSessionFields(t *testing.T) {
	f := newDriveFixture(t)
	markFirstRemotePending(t, f)
	dir := cacheDir(f.base, "firsttest")
	mustTest(t, os.Mkdir(filepath.Join(filepath.Dir(dir), "broken"), 0700))
	cache, err := sessions(f.base)
	if err == nil {
		t.Fatal("unreported damaged cache")
	}
	_, err = sessionFor(cache, writePrefix()+firstID)
	mustTest(t, err)
	for _, field := range []string{"token", "binding"} {
		for _, missing := range []bool{true, false} {
			markFirstRemotePending(t, f)
			raw, err := os.ReadFile(filepath.Join(dir, "session.json"))
			mustTest(t, err)
			var obj testObject
			mustTest(t, decodeStrict(raw, &obj))
			if missing {
				delete(obj, field)
			} else {
				obj[field] = nil
			}
			mustTest(t, saveJSON(dir, "session", obj))
			if _, err := readSession(dir); err == nil {
				t.Fatal("incomplete session", field)
			}
		}
	}
}

func TestWriteCacheMetadata(t *testing.T) {
	path := t.TempDir()
	mustTest(t, verifyCache(path, false))
	file := filepath.Join(path, "vfsMeta", "backend", "object")
	dataPath := filepath.Join(path, "vfs", "backend", "object")
	mustTest(t, os.MkdirAll(filepath.Dir(dataPath), 0700))
	testWrite(t, dataPath, "hello world")
	if verifyCache(path, true) == nil {
		t.Fatal("orphan data")
	}
	mustTest(t, os.MkdirAll(filepath.Dir(file), 0700))
	const record = `{"Dirty":true,"Size":11,"ModTime":"2026-01-01T00:00:00Z","ATime":"2026-01-01T00:00:00Z","Rs":[{"Pos":0,"Size":11}],"Fingerprint":""}`
	testWrite(t, file, record)
	mustTest(t, verifyCache(path, true))
	if verifyCache(path, false) == nil {
		t.Fatal("last close raced idle check")
	}
	for _, data := range []string{`{"Dirty":true}`, `{}`, `{"Dirty":null}`, `broken`, `{"Dirty":true,"Size":11}`, strings.Replace(record, "2026-01-01T00:00:00Z", "invalid", 1), strings.Replace(record, `"Pos":0`, `"Pos":2`, 1), strings.Replace(record, `"Pos":0,"Size":11`, `"Pos":0,"Size":10`, 1)} {
		testWrite(t, file, data)
		if verifyCache(path, true) == nil {
			t.Fatalf("accepted %s", data)
		}
	}
	testWrite(t, file, strings.Replace(record, "true", "false", 1))
	mustTest(t, verifyCache(path, false))
	mustTest(t, os.Remove(dataPath))
	if verifyCache(path, true) == nil {
		t.Fatal("orphan metadata")
	}
	testWrite(t, dataPath, "hello world")
	mustTest(t, os.Symlink(file, file+"-link"))
	if verifyCache(path, false) == nil {
		t.Fatal("linked metadata accepted")
	}
}
