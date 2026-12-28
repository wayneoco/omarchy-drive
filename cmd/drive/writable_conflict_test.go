package main

import (
	"os"
	"path/filepath"
	"testing"
)

func markFirstRemotePending(t *testing.T, f *driveFixture) {
	t.Helper()
	s := writeSession{
		Account: Account{Name: "firsttest", Type: "alias"}, Config: os.Getenv("RCLONE_CONFIG"),
		Token: writePrefix() + firstID, CacheMax: 10, Reserve: 1, Binding: cacheKey("fixture"),
	}
	dir := cacheDir(f.base, s.Name)
	mustTest(t, os.MkdirAll(dir, 0700))
	mustTest(t, saveJSON(dir, "session", s))
}

func TestWorkerWritableConflict(t *testing.T) {
	f := newDriveFixture(t)
	markFirstRemotePending(t, f)
	job := f.job("Backup")
	before := f.snapshot()
	if err := worker("add", cliJSON(job)); err == nil {
		t.Fatal("added and ran a mapping with pending writes")
	}
	checkJSON(t, f.snapshot(), before)
	checkMissing(t, f.home+"/systemctl.log")

	job["ready"] = true
	other := f.job("Backup")
	local := f.home + "/other"
	mustTest(t, os.Mkdir(local, 0700))
	other["id"], other["account"], other["ready"] = secondID, f.second, true
	other["local"], other["identity"] = local, testIdentity(t, local)
	f.seed(job, other)
	testWrite(t, f.local+"/held", "pending")
	testWrite(t, local+"/allowed", "unrelated")
	before = f.snapshot()
	run := cliJSON([]any{job, []string{}, false})
	if _, err := preview("run", run); err == nil {
		t.Fatal("previewed a mapping with pending writes")
	}
	for _, args := range [][]string{
		{"all"}, {"run", run}, {"settings", cliJSON([]any{job, "Download", 15})},
		{"once", "Upload", f.local, "remote", cliJSON(f.first), uploadReview(t, f.local, "folder")},
		{"once", "Download", f.local, "remote", cliJSON(f.first)},
	} {
		if err := worker(args[0], args[1:]...); err == nil {
			t.Fatalf("allowed %v with pending writes", args)
		}
		checkJSON(t, f.snapshot(), before)
	}
	f.do("due")
	checkMissing(t, f.remote+"/held")
	checkFile(t, f.other+"/allowed", "unrelated")
	checkJSON(t, f.state().Jobs[0], job)
	f.do("settings", cliJSON([]any{job, "Backup", 0}))
	checkJSON(t, f.state().Jobs[0]["minutes"], 0)
}

func TestRemoteVersionWritableConflict(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Backup"))
	src := f.home + "/first/" + versionArchive + "/" + firstID + "/20000101T000000Z-1234abcd/old.txt"
	mustTest(t, os.MkdirAll(filepath.Dir(src), 0700))
	testWrite(t, src, "archive")
	out := f.home + "/recovered"
	mustTest(t, os.Mkdir(out, 0700))
	listing := versionRPC(t, "versions", firstID, "remote").(versionListing)
	raw := cliJSON(listing.Entries[0])
	restore := versionRPC(t, "preview-restore", firstID, "remote", raw, out).(versionReview)
	cleanup := versionRPC(t, "preview-cleanup", firstID, "remote", "90").(versionReview)
	markFirstRemotePending(t, f)
	for _, args := range [][]string{
		{"preview-restore", firstID, "remote", raw, out},
		{"restore", firstID, "remote", raw, out, restore.Fingerprint},
		{"preview-cleanup", firstID, "remote", "90"},
		{"cleanup", firstID, "remote", "90", cleanup.Fingerprint},
	} {
		if _, err := request(args); err == nil {
			t.Fatalf("allowed %s with pending writes", args[0])
		}
	}
	checkMissing(t, out+"/old.txt")
	checkFile(t, src, "archive")
	checkJSON(t, versionRPC(t, "versions", firstID, "remote"), listing)
}
