package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// These exercise actual rclone behavior against local aliases. In particular,
// a successful preview is not authorization to exceed the limit later.
func TestMirrorDeletionLimit(t *testing.T) {
	for _, tc := range []struct {
		extras   int
		late     bool
		versions bool
	}{{9, false, false}, {10, false, true}, {11, false, true}, {10, true, false}} {
		t.Run(fmt.Sprintf("extras=%d/late=%t", tc.extras, tc.late), func(t *testing.T) {
			f := newDriveFixture(t)
			job := f.job("Mirror")
			job["minutes"], job["versions"], job["exclude"] = 0, tc.versions, []string{"*.tmp"}
			testWrite(t, f.local+"/keep", "source")
			testWrite(t, f.remote+"/excluded.tmp", "excluded")
			name := func(i int) string { return fmt.Sprintf("extra-%02d", i) }
			for i := 0; i < tc.extras; i++ {
				testWrite(t, f.remote+"/"+name(i), "original")
			}
			before := f.snapshot()
			raw := cliJSON(job)
			_, err := preview("add", raw)
			if f.snapshot() != before || (err != nil) != (tc.extras > 10) {
				t.Fatalf("unexpected preview result: %v", err)
			}
			for i := 0; i < tc.extras; i++ {
				checkFile(t, f.remote+"/"+name(i), "original")
			}
			checkFile(t, f.remote+"/excluded.tmp", "excluded")
			if err != nil {
				if !strings.Contains(err.Error(), "more than ten files") {
					t.Fatal(err)
				}
				return
			}
			if tc.late {
				testWrite(t, f.remote+"/"+name(10), "original")
			}
			f.do("add", raw)
			checkFile(t, f.remote+"/excluded.tmp", "excluded")
			if tc.late {
				// Mirror is not atomic: up to ten deletions may already have occurred.
				remaining, err := os.ReadDir(f.remote)
				mustTest(t, err)
				var extras int
				for _, entry := range remaining {
					if strings.HasPrefix(entry.Name(), "extra-") {
						extras++
					}
				}
				f.checkLatest("Mirror", "deletions")
				if extras == 0 || f.onlyJob()["paused"] != true || f.onlyJob()["blocked"] != true {
					t.Fatal("late extras bypassed the limit or failure was not recorded")
				}
				return
			}
			checkFile(t, f.remote+"/keep", "source")
			for i := 0; i < tc.extras; i++ {
				checkMissing(t, f.remote+"/"+name(i))
				if tc.versions {
					checkVersions(t, f.home+"/first/"+archiveName+"/"+firstID, name(i), "original")
				}
			}
		})
	}
}

func TestTwoWayDeletionLimit(t *testing.T) {
	for _, from := range []string{"local", "remote"} {
		for _, tc := range []struct {
			count int
			late  bool
		}{{9, false}, {10, false}, {11, false}, {10, true}} {
			count := tc.count
			t.Run(fmt.Sprintf("%s/%d/late=%t", from, count, tc.late), func(t *testing.T) {
				f := newDriveFixture(t)
				// Exactly 100 included files: 9%, 10%, or 11% disappear.
				name := func(i int) string { return fmt.Sprintf("/file-%03d", i) }
				for i := 0; i < 100; i++ {
					testWrite(t, f.local+name(i), "original")
				}
				f.do("add", cliJSON(f.job("Two-way")))
				removed, other := f.local, f.remote
				if from == "remote" {
					removed, other = other, removed
				}
				for i := 0; i < count; i++ {
					mustTest(t, os.Remove(removed+name(i)))
				}
				raw := cliJSON([]any{f.onlyJob(), []string{}, false})
				before := f.snapshot()
				_, err := preview("run", raw)
				if f.snapshot() != before || (err != nil) != (count > 10) {
					t.Fatalf("unexpected preview result: %v", err)
				}
				for i := 0; i < count; i++ {
					checkFile(t, other+name(i), "original")
				}
				if err != nil {
					if !strings.Contains(err.Error(), "too many deletions") {
						t.Fatal(err)
					}
					return
				}
				if tc.late {
					// One more loss between review and execution must still abort.
					mustTest(t, os.Remove(removed+name(count)))
					f.do("run", raw)
					checkJSON(t, f.onlyJob()["reason"], "deletions")
					checkJSON(t, f.onlyJob()["paused"], true)
					for i := 0; i <= count; i++ {
						checkFile(t, other+name(i), "original")
					}
					return
				}
				f.do("run", raw)
				for i := 0; i < count; i++ {
					checkMissing(t, other+name(i))
				}
				checkFile(t, other+name(count), "original")
				checkJSON(t, f.onlyJob()["failed"], false)
			})
		}
	}
}

func TestDueDeletionAndRetryLimits(t *testing.T) {
	f := newDriveFixture(t)
	for i := 0; i < 20; i++ {
		testWrite(t, fmt.Sprintf("%s/%d", f.local, i), "original")
	}
	f.do("add", cliJSON(f.job("Two-way")))
	job := f.onlyJob()
	job["last"] = 0 // make the scheduled check due without waiting
	f.seed(job)
	mustTest(t, os.Remove(f.local+"/0"))
	f.do("due")
	blocked := f.onlyJob()
	checkJSON(t, blocked["paused"], true)
	checkJSON(t, blocked["reason"], "deletions")
	checkFile(t, f.remote+"/0", "original")
	// Even the latest retry must not authorize 3/20 deletions.
	mustTest(t, os.Remove(f.local+"/1"))
	mustTest(t, os.Remove(f.local+"/2"))
	meta := f.checkLatest("Two-way", "deletions")
	raw := cliJSON(testObject{"job": blocked, "log": meta["log"]})
	if _, err := preview("retry", raw); err == nil || !strings.Contains(err.Error(), "too many deletions") {
		t.Fatalf("expected retry rejection, got %v", err)
	}
	for _, file := range []string{"0", "1", "2"} {
		checkFile(t, f.remote+"/"+file, "original")
	}
}

func TestOversizedPreviewRefusesApproval(t *testing.T) {
	f := newDriveFixture(t)
	for i := 0; i < 400; i++ {
		testWrite(t, fmt.Sprintf("%s/%s%03d", f.local, strings.Repeat("x", 160), i), "original")
	}
	before := f.snapshot()
	text, err := preview("add", cliJSON(f.job("Backup")))
	if err == nil || !strings.Contains(err.Error(), "Too many results") || text != "" {
		t.Fatalf("expected refusal, got %d preview bytes and %v", len(text), err)
	}
	entries, err := os.ReadDir(f.remote)
	mustTest(t, err)
	if len(entries) != 0 || f.snapshot() != before {
		t.Fatal("oversized preview changed destination or state")
	}
}
