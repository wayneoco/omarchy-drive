package main

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"
)

func (f *driveFixture) checkLatest(mode, reason string) testObject {
	t := f.t
	t.Helper()
	h := f.state().History
	if len(h) == 0 || len(h[0]) != 6 || h[0][2] != (reason == "") {
		t.Fatalf("missing or incorrect transfer event: %v", h)
	}
	meta := h[0][5].(testObject)
	checkJSON(t, meta["mode"], mode)
	if reason == "" {
		checkJSON(t, meta["reason"], nil)
	} else {
		checkJSON(t, meta["reason"], reason)
	}
	if reason != "interrupted" {
		duration, err := meta["duration"].(json.Number).Int64()
		if err != nil || duration < 0 {
			t.Fatalf("invalid duration: %v", meta)
		}
	}
	name := meta["log"].(string)
	if !regexp.MustCompile(`^run-[0-9a-f]{32}$`).MatchString(name) {
		t.Fatalf("unexpected log ID: %q", name)
	}
	_, err := transferLog(name)
	mustTest(t, err)
	return meta
}

func TestWorkerHistoryRetiresOnlyEvictedRunLogs(t *testing.T) {
	f := newDriveFixture(t)
	const kept, evicted = "run-" + firstID, "run-" + secondID
	const symlink = "run-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, name := range []string{kept, evicted, firstID, "manual", "run-other", "../outside"} {
		testWrite(t, f.base+"/"+name+".log", name)
	}
	mustTest(t, os.Symlink(f.base+"/manual.log", f.base+"/"+symlink+".log"))
	entry := func(name string) []any {
		return []any{17, "title", true, firstID, "firsttest", testObject{"log": name, "mode": "Backup", "duration": 1}}
	}
	history := [][]any{entry(kept), {16, "old", true, firstID}, {15, "old", true, "manual", "firsttest"}}
	for len(history) < 29 {
		history = append(history, history[1])
	}
	for _, name := range []string{kept, evicted, firstID, "manual", "run-other", "../outside", symlink} {
		history = append(history, entry(name))
	}
	testWrite(t, f.base+"/state.json", cliJSON(testObject{"account": f.first, "jobs": []any{}, "history": history}))
	f.do("once", "Upload", f.local, "remote", cliJSON(f.first), uploadReview(t, f.local, "folder"))
	f.checkLatest("Upload", "")
	checkJSON(t, f.state().History[1:], history[:29])
	checkMissing(t, f.base+"/"+evicted+".log")
	for _, name := range []string{kept, firstID, "manual", "run-other", "../outside"} {
		checkFile(t, f.base+"/"+name+".log", name)
	}
	checkFile(t, f.base+"/"+symlink+".log", "manual")
}

func TestWorkerInterruptedManualRunKeepsItsLog(t *testing.T) {
	f := newDriveFixture(t)
	const name = "run-" + firstID
	testWrite(t, f.base+"/"+name+".log", "copied one file")
	testWrite(t, f.base+"/state.json", cliJSON(testObject{
		"account": f.first, "jobs": []any{}, "history": []any{},
		"active": "secondtest:notes:work", "active_id": "manual", "progress": "50%",
		"active_run": testObject{"mode": "Upload", "log": name},
		"stats":      testObject{"bytes": 100, "totalBytes": 200, "transfers": 1},
	}))
	f.do("all")
	meta := f.checkLatest("Upload", "interrupted")
	checkJSON(t, meta, testObject{"mode": "Upload", "log": name, "reason": "interrupted", "bytes": 100, "files": 1})
	checkJSON(t, f.state().History[0][1:5], []any{"notes:work", false, "manual", "secondtest"})
	checkFile(t, f.base+"/"+name+".log", "copied one file")
	checkJSON(t, f.state().Jobs, []any{})
}

func TestWorkerFailureReasonAndSuccessAreReviewFields(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Download")
	job["ready"], job["paused"], job["failed"], job["blocked"] = true, true, true, true
	job["last"], job["last_success"], job["reason"] = 120, 110, "deletions"
	f.seed(job)
	before := f.snapshot()
	for _, field := range []string{"reason", "last_success"} {
		old := maps.Clone(job)
		delete(old, field)
		run := cliJSON([]any{old, []string{}, false})
		if _, err := preview("run", run); err == nil {
			t.Fatal("accepted stale " + field)
		}
		f.do("run", run)
		checkFile(t, f.base+"/state.json", before)
	}
	mustTest(t, os.Remove(f.remote))
	f.do("run", cliJSON([]any{job, []string{}, false}))
	failed := f.onlyJob()
	checkJSON(t, failed["last_success"], 110)
	checkJSON(t, failed["blocked"], false)
	checkJSON(t, failed["reason"], "transfer")
	f.checkLatest("Download", "transfer")
	checkJSON(t, failed["last"], f.state().History[0][0])
	mustTest(t, os.Mkdir(f.remote, 0700))
	f.do("run", cliJSON([]any{failed, []string{}, false}))
	job = f.onlyJob()
	checkJSON(t, job["last_success"], job["last"])
	checkJSON(t, job["reason"], nil)
	meta := f.checkLatest("Download", "")
	checkJSON(t, meta["files"], 0)
	checkJSON(t, meta["bytes"], 0)
}

func TestCaptureProgressStatsAndPlainTextFallback(t *testing.T) {
	f := newDriveFixture(t)
	s, err := readState()
	mustTest(t, err)
	s.Active, s.ActiveID = "firsttest:local", firstID
	log, err := os.CreateTemp(f.base, "capture-*.log")
	mustTest(t, err)
	defer log.Close()
	for _, tc := range []struct {
		line, progress string
		stats          testObject
	}{
		{`{"msg":"5 B / 10 B, 50%\n","stats":{"bytes":5,"totalBytes":10,"eta":2.5,"speed":2,"transfers":0,"checks":1}}`, "5 B / 10 B, 50%", testObject{"bytes": 5, "totalBytes": 10, "eta": 2.5, "speed": 2, "transfers": 0}},
		{`{"msg":"copying","stats":{"bytes":6,"transferring":[{"name":"private/Report\n2026.txt","srcFs":"private"},{"name":"notes.md"}]}}`, "copying", testObject{"bytes": 6, "current_file": "Report 2026.txt", "active_files": 2}},
		{`{"msg":"next","stats":{"transferring":[{"name":""},{"name":"sub/猫.txt"}]}}`, "next", testObject{"current_file": "猫.txt", "active_files": 1}},
		{`{"msg":"calculating","stats":{"eta":null,"bytes":7}}`, "calculating", testObject{"bytes": 7}},
		{"8 B / 10 B, 80%", "8 B / 10 B, 80%", nil},
	} {
		_, err := s.captureProgress(strings.NewReader(tc.line), log)
		mustTest(t, err)
		var snapshot testState
		mustTest(t, json.Unmarshal([]byte(f.snapshot()), &snapshot))
		checkJSON(t, snapshot.Progress, tc.progress)
		checkJSON(t, snapshot.Stats, tc.stats)
	}
}

func TestCaptureProgressBoundsLogWithoutLosingDeletionSignal(t *testing.T) {
	f := newDriveFixture(t)
	s, err := readState()
	mustTest(t, err)
	log, err := os.CreateTemp(f.base, "capture-*.log")
	mustTest(t, err)
	defer log.Close()
	lines := "Safety abort: too many deletes\n" + strings.Repeat(strings.Repeat("x", 2000)+"\n", 1010) + "final line\n"
	blocked, err := s.captureProgress(strings.NewReader(lines), log)
	mustTest(t, err)
	text := testRead(t, log.Name())
	if !blocked || len(text) > 2_000_000 || !strings.HasSuffix(text, "final line\n") {
		t.Fatalf("blocked=%v size=%d", blocked, len(text))
	}
}

func TestSaveHistoryDoesNotRetireLogsOnSaveFailure(t *testing.T) {
	dir := t.TempDir()
	const name = "run-" + firstID
	testWrite(t, dir+"/"+name+".log", "still referenced")
	mustTest(t, os.Mkdir(dir+"/state.json", 0700)) // force the final rename to fail
	s := workerState{dir: dir, History: make([]json.RawMessage, 30)}
	s.History[29] = json.RawMessage(cliJSON([]any{17, "title", true, firstID, "firsttest", testObject{"log": name, "mode": "Backup"}}))
	if s.saveHistory(json.RawMessage(`[18,"title",true,"manual","firsttest"]`)) == nil {
		t.Fatal("expected a failed save")
	}
	checkFile(t, dir+"/"+name+".log", "still referenced")
}

func TestWorkerEmptyMergeClearsReasonWithoutClaimingSuccess(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Two-way")
	job["failed"], job["paused"], job["reason"] = true, true, "listing"
	job["last"], job["last_success"] = 120, 110
	f.seed(job)
	f.do("run", cliJSON([]any{job, []string{}, false}))
	waiting := f.onlyJob()
	checkJSON(t, waiting["waiting"], true)
	checkJSON(t, waiting["failed"], false)
	checkJSON(t, waiting["reason"], nil)
	checkJSON(t, waiting["last_success"], 110)
	checkJSON(t, f.state().History, []any{})
}
