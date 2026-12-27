package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanupPreviewAndConfirmation(t *testing.T) {
	for _, side := range []string{"local", "remote"} {
		t.Run(side, func(t *testing.T) {
			f := newDriveFixture(t)
			f.seed(f.job("Two-way"))
			before := f.snapshot()
			root := f.base + "/versions/" + firstID
			if side == "remote" {
				root = f.home + "/first/" + versionArchive + "/" + firstID
			}
			write := func(name string) string {
				path := root + "/" + name
				mustTest(t, os.MkdirAll(filepath.Dir(path), 0700))
				testWrite(t, path, "archive")
				return path
			}
			old := write("20000101T000000Z-1234abcd/sub/[old]*.txt")
			recent := write(time.Now().UTC().Format("20060102T150405Z") + "-1234abcd/keep.txt")
			mustTest(t, os.Chtimes(recent, time.Unix(1, 0), time.Unix(1, 0)))
			unrelated := write("unrecognized/keep.txt")
			testWrite(t, f.local+"/current", "untouched")
			preview := func() versionReview { return versionRPC(t, "preview-cleanup", firstID, side, "90").(versionReview) }
			approve := func(days, key string) error {
				_, err := request([]string{"cleanup", firstID, side, days, key})
				return err
			}
			p := preview()
			if !strings.Contains(p.Text, "[old]*.txt") || strings.Contains(p.Text, "keep.txt") {
				t.Fatal(p.Text)
			}
			if approve("30", p.Fingerprint) == nil || approve("90", "") == nil {
				t.Fatal("accepted wrong approval")
			}
			checkJSON(t, testRead(t, old), "archive")
			listed := versionRPC(t, "versions", firstID, side).(versionListing)
			rootPath := root
			if side == "remote" {
				rootPath = "firsttest:" + versionArchive + "/" + firstID
			}
			testWrite(t, old, "replaced")
			if removeVersion(rootPath, side, listed.Entries[len(listed.Entries)-1]) == nil {
				t.Fatal("removed a version replaced during cleanup")
			}
			if approve("90", p.Fingerprint) == nil {
				t.Fatal("accepted replaced candidate")
			}
			checkJSON(t, testRead(t, old), "replaced")
			mustTest(t, approve("90", preview().Fingerprint))
			if _, err := os.Stat(old); !os.IsNotExist(err) {
				t.Fatal("old version still present")
			}
			checkJSON(t, testRead(t, recent), "archive")
			checkJSON(t, testRead(t, unrelated), "archive")
			checkJSON(t, testRead(t, f.local+"/current"), "untouched")
			checkJSON(t, f.snapshot(), before)
		})
	}
}

func TestCleanupBatchLimit(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var entries []versionEntry
	for i := 30; i <= 42; i++ {
		entries = append(entries, versionEntry{Path: now.AddDate(0, 0, -i).Format("20060102T150405Z") + fmt.Sprintf("-1234abcd/%d", i)})
	}
	batch, err := cleanupBatch(entries, "30", now)
	mustTest(t, err)
	if len(batch) != 10 || batch[0] != entries[12] || batch[9] != entries[3] {
		t.Fatal(batch)
	}
	if _, err := cleanupBatch(entries, "0", now); err == nil {
		t.Fatal("accepted arbitrary retention age")
	}
	unknown := entries[2]
	unknown.Size = -1
	if _, err := cleanupBatch([]versionEntry{unknown}, "30", now); err == nil {
		t.Fatal("included unknown-size document")
	}
	if _, err := cleanupBatch(entries[:1], "30", now); err == nil {
		t.Fatal("included exact cutoff")
	}
}
