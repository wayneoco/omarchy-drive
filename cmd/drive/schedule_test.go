package main

import (
	"errors"
	"os"
	"testing"
)

// Reinstallation preserves the jobs and their baselines but leaves the shared
// timer disabled. A new schedule on a different account cannot authorize them.
func TestPreservedSchedulesRequireRunningTimer(t *testing.T) {
	for _, action := range []string{"add", "settings"} {
		t.Run(action, func(t *testing.T) {
			f := newDriveFixture(t)
			old := f.job("Two-way")
			old["ready"], old["baseline"] = true, firstID
			other := f.job("Backup")
			local := f.home + "/another"
			mustTest(t, os.Mkdir(local, 0700))
			other["local"], other["identity"] = local, testIdentity(t, local)
			other["id"], other["account"] = secondID, f.second
			testWrite(t, local+"/new", "data")
			f.seed(old)
			raw := cliJSON(other)
			if action == "settings" {
				other["minutes"], other["ready"] = 0, true
				f.seed(old, other)
				raw = cliJSON([]any{other, "Backup", 15})
			}
			mustTest(t, os.WriteFile(f.home+"/bin/systemctl", []byte(`#!/bin/sh
case "$*" in
  '--user is-enabled --quiet omarchy-drive.timer') [ "$TEST_TIMER" = running ] || [ "$TEST_TIMER" = stopped ] ;;
  '--user is-active --quiet omarchy-drive.timer') [ "$TEST_TIMER" = running ] || [ "$TEST_TIMER" = disabled-active ] ;;
  *) echo "$*" >> "$HOME/systemctl.log" ;;
esac
`), 0700))
			before := f.snapshot()
			t.Setenv("TEST_TIMER", "disabled")
			if _, err := preview(action, raw); !errors.Is(err, errSharedTimer) {
				t.Fatalf("disabled timer at preview: %v", err)
			}
			t.Setenv("TEST_TIMER", "running")
			_, err := preview(action, raw)
			mustTest(t, err)
			// The timer can stop between preview and approval.
			for _, status := range []string{"disabled", "stopped", "disabled-active"} {
				t.Setenv("TEST_TIMER", status)
				err := worker(action, raw)
				checkMissing(t, f.home+"/systemctl.log", f.other+"/new")
				checkJSON(t, f.snapshot(), before)
				if !errors.Is(err, errSharedTimer) {
					t.Fatalf("%s: expected shared timer refusal, got %v", status, err)
				}
			}
			t.Setenv("TEST_TIMER", "running")
			f.do(action, raw)
			checkMissing(t, f.home+"/systemctl.log")
			jobs := f.state().Jobs
			checkJSON(t, jobs[0], old)
			checkJSON(t, jobs[1]["minutes"], 15)
		})
	}
}
