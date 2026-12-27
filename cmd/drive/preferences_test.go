package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestPreferenceValidationAndLock(t *testing.T) {
	f := newDriveFixture(t)
	before := f.snapshot()
	checkJSON(t, versionRPC(t, "preferences"), preferences{Notifications: "all"})
	path := f.base + "/preferences.json"
	checkMissing(t, path)
	p := preferences{128, 0, "manual"}
	raw := cliJSON(p)
	versionRPC(t, "save-preferences", raw)
	checkJSON(t, versionRPC(t, "preferences"), p)
	info, err := os.Stat(path)
	mustTest(t, err)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("preferences permissions: %v", info.Mode())
	}
	for _, bad := range []string{`{}`, `null`, `{"notifications":"all","download":0}`, `{"notifications":"all","upload":null,"download":0}`, `{"upload":0.1,"download":1,"notifications":"all"}`, `{"upload":0,"download":0,"notifications":"all","extra":42}`, cliJSON(preferences{-1, 0, "manual"}), cliJSON(preferences{0, 1048577, "all"}), cliJSON(preferences{0, 0, "never"})} {
		if _, err := request([]string{"save-preferences", bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	mustTest(t, withWorkerLock(func(s *workerState) error {
		if !errors.Is(savePreferences(raw), errDriveBusy) {
			t.Fatal("save bypassed worker lock")
		}
		return nil
	}))
	checkJSON(t, versionRPC(t, "preferences"), p)
	checkJSON(t, f.snapshot(), before)
	testWrite(t, path, "{")
	if err := worker("due"); err == nil {
		t.Fatal("bad settings silently bypassed")
	}
	checkJSON(t, f.snapshot(), before)
	mustTest(t, os.Remove(path))
	mustTest(t, os.Symlink(f.base+"/state.json", path))
	if _, err := loadPreferences(f.base); err == nil {
		t.Fatal("followed preferences symlink")
	}
}

func TestBandwidthDirection(t *testing.T) {
	for _, tc := range []struct {
		up, down int
		want     string
	}{{0, 0, ""}, {1024, 0, "1024K:off"}, {0, 512, "off:512K"}, {128, 2048, "128K:2048K"}} {
		args := preferences{Upload: tc.up, Download: tc.down}.transferArgs([]string{"copy"})
		want := []string{"copy"}
		if tc.want != "" {
			want = append(want, "--bwlimit", tc.want)
		}
		checkJSON(t, args, want)
	}
}

func TestTransferPreferences(t *testing.T) {
	f := newDriveFixture(t)
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Rename(bin, bin+"-real"))
	mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
printf '%s\n' "$*" >> "$HOME/invocations"
exec "$HOME/bin/rclone-real" "$@"
`), 0700))
	j := f.job("Backup")
	j["ready"] = true
	j["versions"] = true
	f.seed(j)
	testWrite(t, f.remote+"/test", "old")
	testWrite(t, f.local+"/test", "new data")
	notify := f.home + "/notify-send.log"
	versionRPC(t, "save-preferences", cliJSON(preferences{512, 1024, "manual"}))
	f.do("due")
	checkMissing(t, notify)
	checkJSON(t, testRead(t, f.remote+"/test"), "new data")
	if len(f.state().History) != 1 {
		t.Fatal("quiet scheduled success missing from history")
	}
	f.do("all")
	if !strings.Contains(testRead(t, notify), "Transfer complete") {
		t.Fatal("missing manual success")
	}
	mustTest(t, os.Remove(notify))
	versionRPC(t, "save-preferences", cliJSON(preferences{0, 1024, "issues"}))
	f.do("once", "Download", f.home+"/download", "remote", cliJSON(f.first))
	checkMissing(t, notify)
	checkJSON(t, testRead(t, f.home+"/download/test"), "new data")
	listing := versionRPC(t, "versions", firstID, "remote").(versionListing)
	entry := cliJSON(listing.Entries[0])
	dest := f.home + "/recover"
	mustTest(t, os.Mkdir(dest, 0700))
	preview := versionRPC(t, "preview-restore", firstID, "remote", entry, dest).(versionReview)
	versionRPC(t, "restore", firstID, "remote", entry, dest, preview.Fingerprint)
	checkJSON(t, testRead(t, dest+"/test"), "old")
	log := testRead(t, f.home+"/invocations")
	if strings.Count(log, "--bwlimit 512K:1024K") != 2 || strings.Count(log, "--bwlimit off:1024K") != 2 {
		t.Fatal(log)
	}
	mustTest(t, os.Rename(f.local, f.local+"-gone"))
	f.do("all")
	if !strings.Contains(testRead(t, notify), "Mapping paused") {
		t.Fatal("missing safety alert")
	}
}
