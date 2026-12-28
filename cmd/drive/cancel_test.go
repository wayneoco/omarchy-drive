package main

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// Use a bandwidth-limited file on a disposable alias so SIGINT reaches a real
// rclone in mid-transfer. Never infer readiness from a fixed startup delay.
func stopRunningTransfer(t *testing.T, action string, args ...string) string {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- worker(action, args...) }()
	ticker := time.NewTicker(30 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(25 * time.Second)
	var log string
	for {
		select {
		case <-timeout:
			t.Fatal("timed out waiting for rclone transfer or shutdown")
		case err := <-done:
			mustTest(t, err)
			if log == "" {
				t.Fatal("transfer finished before cancellation")
			}
			if err := requestStop(log); !errors.Is(err, errRunEnded) {
				t.Fatal("finished run still cancellable")
			}
			return log
		case <-ticker.C:
			if log != "" {
				continue
			}
			s, err := readState()
			mustTest(t, err)
			if s.ActiveRun == nil || s.Stats == nil || s.Stats.Bytes == nil || *s.Stats.Bytes == 0 {
				continue
			}
			if s.Stats.CurrentFile != "large" || s.Stats.ActiveFiles != 1 {
				t.Errorf("unexpected live file stats: %+v", s.Stats)
			}
			log = s.ActiveRun.Log
			if _, err := request([]string{"stop", "run-" + secondID}); !errors.Is(err, errRunEnded) {
				t.Fatal("stale confirmation accepted")
			}
			if err := withWorkerLock(func(*workerState) error { return nil }); !errors.Is(err, errDriveBusy) {
				t.Fatal("lost worker lock")
			}
			_, err = request([]string{"stop", log})
			mustTest(t, err)
			if err := requestStop(log); err == nil {
				t.Fatal("second stop accepted")
			}
		}
	}
}

func TestStopOneTimeTransfer(t *testing.T) {
	f := newDriveFixture(t)
	mustTest(t, savePreferences(cliJSON(preferences{128, 128, "issues"})))
	testWrite(t, f.local+"/large", strings.Repeat("x", 2<<20))
	log := stopRunningTransfer(t, "once", "Upload", f.local, "remote", cliJSON(f.first), uploadReview(t, f.local, "folder"))
	meta := f.checkLatest("Upload", "cancelled")
	checkJSON(t, meta["log"], log)
	if len(f.state().Jobs) != 0 || len(f.state().History) != 1 {
		t.Fatal("unexpected mapping or history after cancellation")
	}
	if !strings.Contains(testRead(t, f.base+"/"+log+".log"), "Stop requested") {
		t.Fatal("stop not logged")
	}
}

func TestStopTwoWayFinishesAndPausesWithoutResync(t *testing.T) {
	f := newDriveFixture(t)
	testWrite(t, f.local+"/original", "keep")
	f.do("add", cliJSON(f.job("Two-way")))
	job := f.onlyJob()
	other := f.job("Backup")
	other["id"], other["ready"], other["remote"] = secondID, true, "another"
	other["local"] = f.home + "/other"
	mustTest(t, os.Mkdir(f.home+"/other", 0700))
	other["identity"] = testIdentity(t, f.home+"/other")
	testWrite(t, f.home+"/other/next", "not yet")
	f.seed(job, other)
	mustTest(t, savePreferences(cliJSON(preferences{128, 128, "all"})))
	testWrite(t, f.local+"/large", strings.Repeat("x", 1<<20))
	stopRunningTransfer(t, "all")
	f.checkLatest("Two-way", "")
	s := f.state()
	j := s.Jobs[0]
	if j["paused"] != true || j["failed"] == true || j["reason"] != nil {
		t.Fatal(j)
	}
	checkJSON(t, j["last_success"], j["last"])
	checkFile(t, f.remote+"/large", strings.Repeat("x", 1<<20))
	for _, key := range []string{"ready", "baseline"} {
		checkJSON(t, j[key], job[key])
	}
	checkJSON(t, s.Jobs[1], other)
	checkMissing(t, f.home+"/first/another/next")
	checkFile(t, f.remote+"/original", "keep")
	current, err := readState()
	mustTest(t, err)
	command, err := current.command(current.Jobs[0], true)
	mustTest(t, err)
	if strings.Contains(strings.Join(command, " "), "--resync") {
		t.Fatal("stop forced a baseline reset")
	}
	mustTest(t, savePreferences(cliJSON(preferences{Notifications: "all"})))
	payload := cliJSON([]any{j, []string{}, false})
	_, err = preview("run", payload)
	mustTest(t, err)
	f.do("run", payload)
	f.checkLatest("Two-way", "")
	checkJSON(t, f.state().Jobs[0]["paused"], true)
	checkFile(t, f.remote+"/large", strings.Repeat("x", 1<<20))
}

func TestStopDueHoldsLockUntilChildExits(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"] = true
	f.seed(job)
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Rename(bin, bin+"-real"))
	// Hold a graceful exit open so a second client can check the worker lock.
	mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
if [ "$1" != copy ]; then exec "$HOME/bin/rclone-real" "$@"; fi
trap 'echo stopped > "$HOME/stopped"; /usr/bin/sleep 1; exit 0' INT
printf '%s\n' '{"stats":{"bytes":1}}' >&2
n=0
while [ "$n" -lt 100 ]; do /usr/bin/sleep 0.05; n=$((n+1)); done
exit 1
`), 0700))
	done := make(chan error, 1)
	go func() { done <- worker("due") }()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		s, err := readState()
		mustTest(t, err)
		if s.Stats != nil {
			mustTest(t, requestStop(s.ActiveRun.Log))
			if !errors.Is(savePreferences(cliJSON(preferences{Notifications: "all"})), errDriveBusy) {
				t.Fatal("worker released lock before shutdown")
			}
			mustTest(t, <-done)
			checkFile(t, f.home+"/stopped", "stopped\n")
			f.checkLatest("Backup", "cancelled")
			paused := f.onlyJob()
			if paused["failed"] != true || paused["paused"] != true || paused["reason"] != "cancelled" {
				t.Fatal(paused)
			}
			checkJSON(t, paused["last"], 0)
			f.do("resume", firstID)
			checkJSON(t, f.onlyJob(), paused)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no active scheduled transfer")
}
