package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestTransferChildInheritsLock(t *testing.T) {
	f := newDriveFixture(t)
	// A copy child must hold the same open lock description, not a new
	// descriptor opened on the path after a crash.
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Rename(bin, bin+"-real"))
	mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
if [ "$1" = copy ]; then
  test /proc/self/fd/3 -ef "$HOME/.local/state/omarchy-drive/lock" || exit 1
  echo inherited > "$HOME/lock-check"
fi
exec rclone-real "$@"
`), 0700))
	testWrite(t, f.local+"/file", "fixture")
	f.do("once", "Upload", f.local, "remote", cliJSON(f.first), uploadReview(t, f.local, "folder"))
	checkFile(t, f.home+"/lock-check", "inherited\n")
}

func TestReviewInterruptedTransfer(t *testing.T) {
	for _, id := range []string{"manual", firstID} {
		t.Run(id, func(t *testing.T) {
			f := newDriveFixture(t)
			job := f.job("Backup")
			job["minutes"] = 0
			job["ready"] = true
			f.seed(job)
			s, err := readState()
			mustTest(t, err)
			s.Active, s.ActiveID = "firsttest:local", id
			s.ActiveRun = &activeRun{Log: "run-" + firstID, Mode: "Backup"}
			if id == "manual" {
				s.ActiveRun.Mode = "Upload"
			}
			mustTest(t, s.save())
			before := f.snapshot()
			token, err := request([]string{"interruption"})
			if err != nil || token == "" || before != f.snapshot() {
				t.Fatal("expected non-mutating review", err)
			}
			if err := worker("switch", cliJSON(f.second)); err == nil || f.snapshot() != before {
				t.Fatal("account switch silently consumed the interruption")
			}
			resolve := []string{"resolve-interruption", token.(string)}
			mustTest(t, withDriveLock(func() error {
				for _, args := range [][]string{{"interruption"}, resolve} {
					if _, err := request(args); !errors.Is(err, errDriveBusy) {
						t.Fatal("live transfer accepted", err)
					}
				}
				return nil
			}))
			s.ActiveRun.Log = "run-" + strings.Repeat("a", 32)
			testWrite(t, f.base+"/"+s.ActiveRun.Log+".log", "partial transfer")
			mustTest(t, s.save())
			if _, err := request(resolve); err == nil {
				t.Fatal("stale review accepted")
			}
			resolve[1], err = interruption("")
			mustTest(t, err)
			_, err = request(resolve)
			mustTest(t, err)
			if _, err := request(resolve); err == nil {
				t.Fatal("repeated recovery accepted")
			}
			after, err := readState()
			mustTest(t, err)
			if after.hasTransfer() || len(after.History) != 1 || after.Jobs[0].Paused != (id != "manual") {
				t.Fatal("wrong recovery state")
			}
			f.checkLatest(s.ActiveRun.Mode, "interrupted")
			checkMissing(t, f.home+"/systemctl.log")
		})
	}
}

func TestIncompleteTransferMarkers(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Backup"))
	s, err := readState()
	mustTest(t, err)
	s.ActiveRun = &activeRun{Log: "run-" + firstID, Mode: "Backup"}
	mustTest(t, s.save())
	before := f.snapshot()
	token, err := interruption("")
	mustTest(t, err)
	if token == "" || diagnose().State != "interrupted" {
		t.Fatal("unrecognized run marker")
	}
	if _, err := interruption(token); err == nil || worker("due") == nil || f.snapshot() != before {
		t.Fatal("unattributable run must remain blocked")
	}
	s.ActiveID, s.ActiveRun = firstID, nil
	mustTest(t, s.save())
	token, err = interruption("")
	mustTest(t, err)
	_, err = interruption(token)
	mustTest(t, err)
	if f.onlyJob()["reason"] != "interrupted" {
		t.Fatal("legacy mapping did not pause")
	}
}

func TestAmbiguousManualInterruption(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["id"] = "manual"
	f.seed(job)
	s, err := readState()
	mustTest(t, err)
	s.Active, s.ActiveID = "firsttest:local", "manual"
	s.ActiveRun = &activeRun{Log: "run-" + firstID, Mode: "Backup"}
	mustTest(t, s.save())
	before := f.snapshot()
	token, err := interruption("")
	mustTest(t, err)
	if _, err := interruption(token); err == nil || f.snapshot() != before {
		t.Fatal("ambiguous manual interruption consumed")
	}
}

func TestTimerFailurePreservesReviewedSettings(t *testing.T) {
	for _, minutes := range []int{0, 15} {
		f := newDriveFixture(t)
		job := f.job("Two-way")
		job["minutes"], job["ready"], job["baseline"] = minutes, true, firstID
		f.seed(job)
		testWrite(t, f.remote+"/extra", "untouched")
		testWrite(t, f.local+"/keep", "local")
		mode, schedule := "Mirror", 0
		if minutes == 0 {
			mode, schedule = "Backup", 15
		}
		edit := cliJSON([]any{f.onlyJob(), mode, schedule})
		_, err := preview("settings", edit)
		mustTest(t, err)
		before := f.snapshot()
		mustTest(t, os.WriteFile(f.home+"/bin/systemctl", []byte("#!/bin/sh\nexit 1\n"), 0700))
		err = worker("settings", edit)
		if err == nil || !strings.Contains(err.Error(), "Settings not saved") || before != f.snapshot() {
			t.Fatal("failed timer operation committed reviewed settings", err)
		}
		checkFile(t, f.remote+"/extra", "untouched")
		checkMissing(t, f.remote+"/keep")
	}
}
