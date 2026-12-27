package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func versionRPC(t *testing.T, args ...string) any {
	t.Helper()
	value, err := request(args)
	mustTest(t, err)
	return value
}

func TestRecoveryReviewedCopy(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Download")) // Old versions remain available even if disabled now.
	const name = "20250101T000000Z-1234abcd/notes/report [a].txt"
	src := f.base + "/versions/" + firstID + "/" + name
	mustTest(t, os.MkdirAll(filepath.Dir(src), 0700))
	testWrite(t, src, "original")
	out := f.home + "/recovered"
	mustTest(t, os.Mkdir(out, 0700))
	before := f.snapshot()
	listing := versionRPC(t, "versions", firstID, "local").(versionListing)
	if listing.Bytes != 8 || len(listing.Entries) != 1 {
		t.Fatal(listing)
	}
	raw := cliJSON(listing.Entries[0])
	args := []string{firstID, "local", raw, out}
	preview := func() versionReview {
		return versionRPC(t, append([]string{"preview-restore"}, args...)...).(versionReview)
	}
	reviewed := preview()
	dest := out + "/report [a].txt"
	if !strings.Contains(reviewed.Text, dest) || !strings.Contains(reviewed.Text, name) {
		t.Fatal(reviewed.Text)
	}
	apply := func(key string) error {
		_, err := request([]string{"restore", firstID, "local", raw, out, key})
		return err
	}
	if apply("") == nil {
		t.Fatal("accepted missing approval")
	}
	mustTest(t, os.Rename(out, out+"-old"))
	mustTest(t, os.Mkdir(out, 0700))
	if apply(reviewed.Fingerprint) == nil {
		t.Fatal("accepted replaced destination")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("unexpected file before confirmation")
	}
	current := preview()
	mustTest(t, apply(current.Fingerprint))
	checkJSON(t, testRead(t, dest), "original")
	checkJSON(t, testRead(t, src), "original")
	if apply(current.Fingerprint) == nil {
		t.Fatal("overwrote existing copy")
	}
	mustTest(t, os.Remove(dest))
	testWrite(t, src, "changed version")
	if apply(current.Fingerprint) == nil {
		t.Fatal("accepted stale version")
	}
	checkJSON(t, f.snapshot(), before)
}

func TestRestoreFromActualBackup(t *testing.T) {
	f := newDriveFixture(t)
	j := f.job("Backup")
	j["versions"], j["ready"] = true, true
	f.seed(j)
	testWrite(t, f.remote+"/document.txt", "previous")
	testWrite(t, f.local+"/document.txt", "replacement")
	f.do("all")
	f.do("switch", cliJSON(f.second))
	before := f.snapshot()
	listing := versionRPC(t, "versions", firstID, "remote").(versionListing)
	if len(listing.Entries) != 1 || listing.Bytes != 8 {
		t.Fatalf("unexpected listing: %+v", listing)
	}
	out := f.home + "/recovered"
	mustTest(t, os.Mkdir(out, 0700))
	raw := cliJSON(listing.Entries[0])
	preview := versionRPC(t, "preview-restore", firstID, "remote", raw, out).(versionReview)
	versionRPC(t, "restore", firstID, "remote", raw, out, preview.Fingerprint)
	checkJSON(t, testRead(t, out+"/document.txt"), "previous")
	checkJSON(t, testRead(t, f.remote+"/document.txt"), "replacement")
	checkJSON(t, f.snapshot(), before)
}

func TestRemoteRestoreRechecksAfterDownload(t *testing.T) {
	for _, scenario := range []string{"replacement", "missing", "listing-failed"} {
		t.Run(scenario, func(t *testing.T) {
			f := newDriveFixture(t)
			f.seed(f.job("Backup"))
			src := f.home + "/first/" + versionArchive + "/" + firstID + "/" + restoreStamp + "report"
			mustTest(t, os.MkdirAll(filepath.Dir(src), 0700))
			testWrite(t, src, "reviewed")
			out := f.home + "/recovered"
			mustTest(t, os.Mkdir(out, 0700))
			before := f.snapshot()
			listing := versionRPC(t, "versions", firstID, "remote").(versionListing)
			raw := cliJSON(listing.Entries[0])
			review := versionRPC(t, "preview-restore", firstID, "remote", raw, out).(versionReview)

			// Change the archive only after the worker has accepted the review.
			bin := f.home + "/bin/rclone"
			mustTest(t, os.Rename(bin, bin+"-real"))
			t.Setenv("TEST_SOURCE", src)
			t.Setenv("TEST_SCENARIO", scenario)
			mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
set -e
if [ "$1" = cat ]; then
  if [ "$TEST_SCENARIO" = replacement ]; then
    printf replaced > "$TEST_SOURCE"
    /usr/bin/touch -t 202001010000 "$TEST_SOURCE"
  fi
  "$HOME/bin/rclone-real" "$@"
  if [ "$TEST_SCENARIO" = missing ]; then /bin/rm "$TEST_SOURCE"; fi
  printf done > "$HOME/downloaded"
  exit 0
fi
if [ "$1" = lsjson ] && [ -f "$HOME/downloaded" ] && [ "$TEST_SCENARIO" = listing-failed ]; then exit 1; fi
exec "$HOME/bin/rclone-real" "$@"
`), 0700))
			_, err := request([]string{"restore", firstID, "remote", raw, out, review.Fingerprint})
			checkFile(t, f.home+"/downloaded", "done")
			if err == nil || (scenario != "listing-failed" && !errors.Is(err, errVersionChanged)) {
				t.Fatalf("expected refusal after download, got %v", err)
			}
			assertRestoreEmpty(t, out)
			checkJSON(t, f.snapshot(), before)
		})
	}
}

func TestCloudDocumentDoesNotBlockOtherVersions(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Backup"))
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Remove(bin)) // fixture symlink only
	const stamp = "20010101T000000Z-abcd0123/"
	prefix := versionArchive + "/" + firstID + "/" + stamp
	rows := []testObject{
		{"Path": prefix + "export.docx", "Size": -1, "IsDir": false, "ModTime": "2000-01-01T00:00:00Z"},
		{"Path": prefix + "notes.txt", "Size": 12, "IsDir": false, "ModTime": "2000-01-01T00:00:00Z"},
	}
	mock := "#!/bin/sh\ncase $1 in\nlistremotes) echo '" + cliJSON([]testObject{f.first}) + "';;\nlsjson) echo '" + cliJSON(rows) + "';;\n*) exit 1;;\nesac\n"
	mustTest(t, os.WriteFile(bin, []byte(mock), 0700))
	listing := versionRPC(t, "versions", firstID, "remote").(versionListing)
	if listing.Skipped != 1 || listing.Bytes != 12 || len(listing.Entries) != 1 {
		t.Fatal(listing)
	}
	preview := versionRPC(t, "preview-cleanup", firstID, "remote", "90").(versionReview)
	if strings.Contains(preview.Text, "export.docx") || !strings.Contains(preview.Text, "notes.txt") {
		t.Fatal(preview.Text)
	}
}

func TestVersionRequestsRespectLockAndInterruptedState(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Two-way"))
	args := []string{"versions", firstID, "local"}
	mustTest(t, withWorkerLock(func(s *workerState) error {
		if _, err := request(args); err != errDriveBusy {
			t.Fatalf("unexpected lock result: %v", err)
		}
		s.Active = "interrupted"
		s.ActiveID = firstID
		return s.save()
	}))
	before := f.snapshot()
	if _, err := request(args); err == nil {
		t.Fatal("accepted interrupted state")
	}
	checkJSON(t, f.snapshot(), before)
}
