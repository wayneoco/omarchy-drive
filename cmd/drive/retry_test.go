package main

import (
	"errors"
	"os"
	"testing"
)

func TestGuidedRetryRequiresLatestPausedFailure(t *testing.T) {
	f := newDriveFixture(t)
	j := f.job("Backup")
	j["ready"], j["versions"], j["exclude"] = true, true, []string{"*.tmp"}
	f.seed(j)
	testWrite(t, f.local+"/report", "new report")
	testWrite(t, f.local+"/skip.tmp", "excluded")
	testWrite(t, f.remote+"/report", "old")
	// A second preflight failure can leave all mapping fields unchanged.
	mustTest(t, os.Rename(f.local, f.local+"-away"))
	f.do("all")
	failed := f.onlyJob()
	payload := func() string {
		return cliJSON(testObject{"job": f.onlyJob(), "log": f.checkLatest("Backup", "local")["log"]})
	}
	first := payload()
	if _, err := preview("retry", first); err == nil {
		t.Fatal("preview accepted missing folder")
	}
	mustTest(t, os.Rename(f.local+"-away", f.local))
	f.dryRun("retry", first, "report")
	mustTest(t, os.Rename(f.local, f.local+"-away"))
	f.do("run", cliJSON([]any{failed, []string{"*.tmp"}, true}))
	mustTest(t, os.Rename(f.local+"-away", f.local))
	checkJSON(t, f.onlyJob(), failed)
	latest := payload()
	if first == latest {
		t.Fatal("attempt identity was reused")
	}
	before := f.snapshot()
	for _, raw := range []string{first, `{}`, cliJSON(testObject{"job": failed, "log": "../wrong"})} {
		if _, err := preview("retry", raw); !errors.Is(err, errStaleMapping) {
			t.Fatalf("stale preview: %v", err)
		}
		if err := worker("retry", raw); err != nil {
			t.Fatal(err)
		} // stale worker notifies without running
		checkJSON(t, f.snapshot(), before)
	}
	f.do("switch", cliJSON(f.second))
	f.dryRun("retry", latest, "report")
	checkFile(t, f.remote+"/report", "old")
	f.do("retry", latest)
	f.checkLatest("Backup", "")
	checkFile(t, f.remote+"/report", "new report")
	checkMissing(t, f.remote+"/skip.tmp", f.other+"/report")
	checkVersions(t, f.home+"/first/"+archiveName+"/"+firstID, "report", "old")
	after := f.onlyJob()
	checkJSON(t, after["paused"], true)
	checkJSON(t, after["failed"], false)
	if _, err := preview("retry", latest); !errors.Is(err, errStaleMapping) {
		t.Fatal("completed failure replayed")
	}
}
