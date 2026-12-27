package main

import (
	"os"
	"strings"
	"testing"
)

// Replace only the fixture's rclone launcher. The worker has already saved its
// active marker before this child starts. Force a progress rename failure, then
// write more than a pipe buffer before restoring the marker and running bisync.
func injectProgressFailure(t *testing.T, f *driveFixture, scenario string) {
	t.Helper()
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Rename(bin, bin+"-real"))
	t.Setenv("TEST_FAILURE", scenario)
	mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
set -e
if [ "$1" != bisync ]; then exec "$HOME/bin/rclone-real" "$@"; fi
state="$HOME/.local/state/omarchy-drive/state.json"
if [ "$TEST_FAILURE" = oversized ]; then
  /usr/bin/head -c 3000000 /dev/zero >&2
else
  /bin/mv "$state" "$state.saved"
  /bin/mkdir "$state"
  printf '%s\n' '{"stats":{"bytes":17}}' >&2
  /usr/bin/yes 'still working' | /usr/bin/head -c 3000000 >&2
  /bin/rmdir "$state"
  /bin/mv "$state.saved" "$state"
fi
if /usr/bin/flock -n "$HOME/.local/state/omarchy-drive/lock" /usr/bin/true; then exit 2; fi
printf drained > "$HOME/drained"
if [ "$TEST_FAILURE" = child ]; then exit 1; fi
if [ "$TEST_FAILURE" = final ]; then
  /bin/mv "$state" "$state.saved"
  /bin/mkdir "$state"
fi
exec "$HOME/bin/rclone-real" "$@"
`), 0700))
}

func TestBisyncDrainsAfterLogFailure(t *testing.T) {
	log, err := os.Open(os.DevNull) // Read-only: the first log write fails.
	mustTest(t, err)
	defer log.Close()
	for _, mode := range []string{"Two-way", "Backup"} {
		run := &activeRun{Mode: mode}
		s := &workerState{ActiveRun: run}
		stream := strings.NewReader("first line\nSafety abort: too many deletes\n" + strings.Repeat("x", 100000))
		blocked, err := s.captureProgress(stream, log)
		if mode == "Two-way" {
			if !blocked {
				t.Fatal("lost deletion warning after log failure")
			}
			if err != nil || stream.Len() != 0 || !run.progressLost {
				t.Fatal("bisync reporting failure did not drain the stream")
			}
		} else if err == nil || run.progressLost {
			t.Fatal("one-way log failure was suppressed")
		}
	}
}

func TestBisyncProgressFailureStopsBatch(t *testing.T) {
	f := newDriveFixture(t)
	testWrite(t, f.local+"/first", "original")
	f.do("add", cliJSON(f.job("Two-way")))
	job := f.onlyJob()
	job["last"] = 0
	other := f.job("Backup")
	local := f.home + "/other"
	mustTest(t, os.Mkdir(local, 0700))
	other["id"], other["account"], other["ready"] = secondID, f.second, true
	other["local"], other["identity"] = local, testIdentity(t, local)
	testWrite(t, local+"/later", "not yet")
	f.seed(job, other)
	testWrite(t, f.local+"/added", "next")
	injectProgressFailure(t, f, "save")
	f.do("due")
	f.checkLatest("Two-way", "")
	checkFile(t, f.remote+"/added", "next")
	jobs := f.state().Jobs
	checkJSON(t, jobs[0]["paused"], true)
	checkJSON(t, jobs[1], other)
	checkMissing(t, f.other+"/later")
}

func TestBisyncFinalSaveStillRequired(t *testing.T) {
	f := newDriveFixture(t)
	testWrite(t, f.local+"/first", "original")
	injectProgressFailure(t, f, "final")
	if worker("add", cliJSON(f.job("Two-way"))) == nil {
		t.Fatal("final state failure was ignored")
	}
	checkFile(t, f.remote+"/first", "original")
	// Undo only the fixture's rename obstruction. The last persisted state
	// must still identify an interrupted transfer, not a successful run.
	path := f.base + "/state.json"
	mustTest(t, os.Remove(path))
	mustTest(t, os.Rename(path+".saved", path))
	s, err := readState()
	mustTest(t, err)
	if !s.hasTransfer() || len(s.History) != 0 || s.Jobs[0].LastSuccess != 0 {
		t.Fatal("lost active marker or published success without a final save")
	}
}

func TestBisyncSurvivesProgressFailure(t *testing.T) {
	for _, scenario := range []string{"save", "oversized", "child"} {
		t.Run(scenario, func(t *testing.T) {
			f := newDriveFixture(t)
			mustTest(t, savePreferences(cliJSON(preferences{Notifications: "issues"})))
			testWrite(t, f.local+"/first", "original")
			injectProgressFailure(t, f, scenario)
			f.do("add", cliJSON(f.job("Two-way")))
			checkFile(t, f.home+"/drained", "drained")
			job := f.onlyJob()
			checkJSON(t, job["paused"], true)
			if scenario == "child" {
				f.checkLatest("Two-way", "transfer")
				checkJSON(t, job["ready"], false)
				checkMissing(t, f.remote+"/first")
				return
			}
			checkFile(t, f.remote+"/first", "original")
			checkJSON(t, job["ready"], true)
			checkJSON(t, job["last_success"], job["last"])
			meta := f.checkLatest("Two-way", "")
			if meta["bytes"] != nil || !strings.Contains(testRead(t, f.home+"/notify-send.log"), "progress") {
				t.Fatal("expected a warning without partial transfer totals")
			}
			// Review a real follow-up without resetting the successful baseline.
			bin := f.home + "/bin/rclone"
			mustTest(t, os.Rename(bin+"-real", bin))
			s, err := readState()
			mustTest(t, err)
			if s.hasTransfer() || s.Jobs[0].initialMerge() {
				t.Fatal("successful bisync left active state or requires a new merge")
			}
			testWrite(t, f.remote+"/second", "next")
			raw := cliJSON([]any{job, []string{}, false})
			_, err = preview("run", raw)
			mustTest(t, err)
			f.do("run", raw)
			checkFile(t, f.local+"/second", "next")
			checkJSON(t, f.onlyJob()["paused"], true)
		})
	}
}
