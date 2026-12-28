package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Use only the worker/preview argv and on-disk JSON contracts, not worker types.
type testObject = map[string]any

type testState struct {
	Account          testObject
	Jobs             []testObject
	History          [][]any
	Active, Progress string
	ActiveID         string `json:"active_id"`
	Stats            testObject
	ActiveRun        testObject `json:"active_run"`
}

const (
	firstID     = "1234567890abcdef1234567890abcdef"
	secondID    = "fedcba0987654321fedcba0987654321"
	archiveName = "Omarchy Drive Versions"
)

type driveFixture struct {
	t                                *testing.T
	home, base, local, remote, other string
	first, second                    testObject
}

func mustTest(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func cliJSON(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func checkJSON(t *testing.T, got, want any) {
	t.Helper()
	if cliJSON(got) != cliJSON(want) {
		t.Fatalf("got %s, want %s", cliJSON(got), cliJSON(want))
	}
}

func testWrite(t *testing.T, path, text string) {
	t.Helper()
	mustTest(t, os.WriteFile(path, []byte(text), 0600))
}

func testRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	mustTest(t, err)
	return string(b)
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	if got := testRead(t, path); got != want {
		t.Fatalf("%s contains %q, want %q", path, got, want)
	}
}

func checkMissing(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be absent, got %v", path, err)
		}
	}
}

func checkVersions(t *testing.T, root, name string, want ...string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, "*", name))
	mustTest(t, err)
	var got []string
	for _, path := range paths {
		got = append(got, testRead(t, path))
	}
	slices.Sort(got)
	slices.Sort(want)
	checkJSON(t, got, want)
}

func newDriveFixture(t *testing.T) *driveFixture {
	t.Helper()
	rclone, err := exec.LookPath("rclone")
	if err != nil {
		t.Skip("integration tests require rclone")
	}
	home := t.TempDir()
	f := &driveFixture{
		t: t, home: home, base: home + "/.local/state/omarchy-drive",
		local: home + "/local", remote: home + "/first/remote", other: home + "/second/remote",
		first:  testObject{"name": "firsttest", "type": "alias"},
		second: testObject{"name": "secondtest", "type": "alias"},
	}
	bin := home + "/bin"
	for _, dir := range []string{bin, f.local, f.remote, f.other} {
		mustTest(t, os.MkdirAll(dir, 0700))
	}
	// Do not inherit environment-defined remotes, flags or credentials.
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(key, "RCLONE_") {
			t.Setenv(key, "") // restore the old value at cleanup
			mustTest(t, os.Unsetenv(key))
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", home+"/.local/state")
	t.Setenv("XDG_CACHE_HOME", home+"/.cache")
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	t.Setenv("RCLONE_CONFIG", home+"/rclone.conf")
	testWrite(t, home+"/rclone.conf", fmt.Sprintf("[firsttest]\ntype = alias\nremote = %s/first\n[secondtest]\ntype = alias\nremote = %s/second\n", home, home))
	mustTest(t, os.Symlink(rclone, bin+"/rclone"))
	for _, name := range []string{"systemctl", "notify-send"} {
		mustTest(t, os.WriteFile(bin+"/"+name, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$HOME/"+name+".log\"\n"), 0700))
	}
	t.Setenv("PATH", bin)
	f.do("init")
	var initial testObject
	mustTest(t, json.Unmarshal([]byte(f.snapshot()), &initial))
	checkJSON(t, initial, testObject{"account": nil, "jobs": []any{}, "history": []any{}})
	f.do("switch", cliJSON(f.first))
	return f
}

func (f *driveFixture) do(action string, args ...string) {
	f.t.Helper()
	if err := worker(action, args...); err != nil {
		f.t.Fatalf("worker %s %q: %v", action, args, err)
	}
}

func (f *driveFixture) snapshot() string {
	f.t.Helper()
	return testRead(f.t, f.base+"/state.json")
}

func (f *driveFixture) state() testState {
	f.t.Helper()
	var s testState
	decoder := json.NewDecoder(strings.NewReader(f.snapshot()))
	decoder.UseNumber() // preserve even large inode numbers in edits
	mustTest(f.t, decoder.Decode(&s))
	if s.Active != "" || s.ActiveID != "" || s.Progress != "" || s.Stats != nil || s.ActiveRun != nil {
		f.t.Fatalf("transfer still marked active: %+v", s)
	}
	return s
}

func (f *driveFixture) onlyJob() testObject {
	f.t.Helper()
	s := f.state()
	if len(s.Jobs) != 1 {
		f.t.Fatalf("expected one job, got %v", s.Jobs)
	}
	return s.Jobs[0]
}

func (f *driveFixture) seed(jobs ...testObject) {
	f.t.Helper()
	testWrite(f.t, f.base+"/state.json", cliJSON(testObject{"jobs": jobs, "history": []any{}, "account": f.first}))
}

func (f *driveFixture) dryRun(action, payload, filename string) {
	f.t.Helper()
	before := f.snapshot()
	out, err := preview(action, payload)
	mustTest(f.t, err)
	if !strings.Contains(out, filename) {
		f.t.Fatalf("%s preview missing %q: %s", action, filename, out)
	}
	checkFile(f.t, f.base+"/state.json", before)
}

func testIdentity(t *testing.T, path string) []uint64 {
	t.Helper()
	var stat syscall.Stat_t
	mustTest(t, syscall.Stat(path, &stat))
	return []uint64{uint64(stat.Dev), uint64(stat.Ino)}
}

func (f *driveFixture) job(mode string) testObject {
	f.t.Helper()
	return testObject{
		"id": firstID, "mode": mode, "local": f.local, "remote": "remote", "account": f.first,
		"minutes": 15, "identity": testIdentity(f.t, f.local), "paused": false, "ready": false, "last": 0,
		"exclude": []string{}, "versions": false,
	}
}

func TestWorkerBackupMirrorAndRemoteVersions(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["versions"], job["exclude"] = true, []string{"*.tmp"}
	testWrite(t, f.local+"/doc", "updated")
	testWrite(t, f.local+"/cache.tmp", "ignore")
	testWrite(t, f.remote+"/doc", "one")
	testWrite(t, f.remote+"/extra", "remote only")
	testWrite(t, f.remote+"/keep.tmp", "excluded")
	f.dryRun("add", cliJSON(job), "doc")
	checkFile(t, f.remote+"/doc", "one")
	f.do("add", cliJSON(job))
	checkFile(t, f.remote+"/doc", "updated")
	checkFile(t, f.remote+"/extra", "remote only")
	checkMissing(t, f.remote+"/cache.tmp")
	current := f.onlyJob()
	checkJSON(t, current["last_success"], current["last"])
	meta := f.checkLatest("Backup", "")
	checkJSON(t, meta["bytes"], 7)
	checkJSON(t, meta["files"], 1)
	checkJSON(t, f.state().History, [][]any{{current["last"], "local", true, firstID, "firsttest", meta}})
	log, err := transferLog(meta["log"].(string))
	mustTest(t, err)
	if !strings.Contains(log, "doc: Copied") || strings.Contains(log, `"stats":`) {
		t.Fatalf("expected readable rclone log, got %q", log)
	}
	for _, key := range []string{"id", "local", "remote", "account", "identity", "versions", "exclude"} {
		checkJSON(t, current[key], job[key])
	}
	testWrite(t, f.local+"/doc", "another update")
	run := cliJSON([]any{current, []string{"*.tmp"}, true})
	f.dryRun("run", run, "doc")
	checkFile(t, f.remote+"/doc", "updated")
	f.do("run", run)
	checkFile(t, f.remote+"/doc", "another update")
	if f.checkLatest("Backup", "")["log"] == meta["log"] {
		t.Fatal("reused a mapping log")
	}
	checkFile(t, f.base+"/"+meta["log"].(string)+".log", log)
	checkVersions(t, f.home+"/first/"+archiveName+"/"+firstID, "doc", "one", "updated")
	edit := cliJSON([]any{f.onlyJob(), "Mirror", 0})
	f.dryRun("settings", edit, "extra")
	checkFile(t, f.remote+"/extra", "remote only")
	f.do("settings", edit)
	checkMissing(t, f.remote+"/extra")
	checkFile(t, f.remote+"/keep.tmp", "excluded")
	testWrite(t, f.remote+"/new", "unreviewed")
	f.do("all")
	f.do("due")
	checkFile(t, f.remote+"/new", "unreviewed")
}

func TestWorkerDownloadScheduleAndPause(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Download")
	job["ready"] = true
	f.seed(job)
	testWrite(t, f.remote+"/a", "download")
	f.do("due")
	checkFile(t, f.local+"/a", "download")
	testWrite(t, f.remote+"/later", "later")
	f.do("due")
	f.do("pause", firstID)
	f.do("all")
	checkMissing(t, f.local+"/later")
	if len(f.state().History) != 1 || f.onlyJob()["paused"] != true {
		t.Fatalf("due/paused job was not skipped: %s", f.snapshot())
	}
	f.do("resume", firstID)
	f.do("all")
	checkFile(t, f.local+"/later", "later")
}

func TestWorkerScheduleOnlyAndStaleSettings(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Two-way")
	job["minutes"], job["paused"], job["waiting"], job["ready"] = 0, true, true, true
	job["baseline"], job["versions"], job["exclude"] = secondID, true, []string{"*.tmp"}
	f.seed(job)
	testWrite(t, f.local+"/file", "stay local")
	f.do("settings", cliJSON([]any{job, "Two-way", 60}))
	updated := maps.Clone(job)
	updated["minutes"] = 60
	checkJSON(t, f.onlyJob(), updated)
	checkFile(t, f.home+"/systemctl.log", "--user enable --now omarchy-drive.timer\n")
	_ = worker("settings", cliJSON([]any{job, "Backup", 15}))
	checkJSON(t, f.onlyJob(), updated)
	f.do("settings", cliJSON([]any{updated, "Two-way", 0}))
	checkFile(t, f.home+"/systemctl.log", "--user enable --now omarchy-drive.timer\n--user disable --now omarchy-drive.timer\n")
	checkJSON(t, f.onlyJob(), job)
	checkJSON(t, f.state().History, []any{})
	checkMissing(t, f.remote+"/file")
}

func TestWorkerManualScheduleAndSharedTimer(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"] = true
	other := maps.Clone(job)
	other["id"], other["account"], other["local"] = secondID, f.second, f.home+"/another"
	mustTest(t, os.Mkdir(other["local"].(string), 0700))
	other["identity"] = testIdentity(t, other["local"].(string))
	f.seed(job, other)
	if worker("settings", cliJSON([]any{job, "Mirror", 60})) == nil {
		t.Fatal("accepted scheduled mirror")
	}
	f.do("settings", cliJSON([]any{job, "Backup", 0}))
	job["minutes"] = 0
	checkJSON(t, f.state().Jobs, []testObject{job, other})
	checkMissing(t, f.home+"/systemctl.log")
	testWrite(t, f.local+"/manual", "manual only")
	f.do("due")
	checkMissing(t, f.remote+"/manual")
	f.do("all")
	checkFile(t, f.remote+"/manual", "manual only")
	f.do("remove", secondID)
	checkFile(t, f.home+"/systemctl.log", "--user disable --now omarchy-drive.timer\n")
	checkJSON(t, f.onlyJob()["id"], firstID)
}

func TestWorkerModeEditStartsNewBaseline(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Two-way")
	job["paused"], job["waiting"], job["ready"] = true, true, true
	job["baseline"], job["versions"], job["exclude"] = secondID, true, []string{"*.tmp"}
	f.seed(job)
	testWrite(t, f.local+"/file", "example")
	testWrite(t, f.local+"/skip.tmp", "ignore")
	f.do("settings", cliJSON([]any{job, "Backup", 60}))
	backup := f.onlyJob()
	if backup["waiting"] == true || backup["ready"] != true || backup["failed"] == true || backup["paused"] != true {
		t.Fatalf("unexpected backup: %v", backup)
	}
	checkFile(t, f.remote+"/file", "example")
	checkMissing(t, f.remote+"/skip.tmp")
	testWrite(t, f.remote+"/second", "second")
	f.do("settings", cliJSON([]any{backup, "Two-way", 15}))
	merged := f.onlyJob()
	checkFile(t, f.local+"/second", "second")
	if baseline, _ := merged["baseline"].(string); baseline == "" || baseline == secondID {
		t.Fatalf("expected fresh baseline: %v", merged)
	}
	for _, key := range []string{"id", "account", "local", "remote", "identity", "versions", "exclude", "paused"} {
		checkJSON(t, merged[key], job[key])
	}
}

func TestWorkerTwoWayEmptyUntilLocalFilesAppear(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Two-way")
	job["exclude"], job["versions"] = []string{"*.tmp"}, true
	mustTest(t, os.Mkdir(f.remote+"/empty", 0700))
	testWrite(t, f.local+"/skip.tmp", "ignore")
	f.do("add", cliJSON(job))
	f.do("all")
	waiting := f.onlyJob()
	if waiting["ready"] != true || waiting["waiting"] != true || waiting["paused"] != false {
		t.Fatalf("unexpected waiting job: %v", waiting)
	}
	checkJSON(t, f.state().History, []any{})
	checkJSON(t, waiting["last_success"], nil)
	checkMissing(t, f.base+"/"+firstID, f.home+"/notify-send.log")
	waiting["last"] = 0
	f.seed(waiting)
	testWrite(t, f.local+"/first", "hello")
	f.do("due")
	checkFile(t, f.remote+"/first", "hello")
	checkMissing(t, f.remote+"/skip.tmp")
	if f.onlyJob()["waiting"] == true {
		t.Fatal("still waiting after first transfer")
	}
	// An established tree becoming empty is a deletion, not a fresh merge.
	mustTest(t, os.Remove(f.local+"/first"))
	f.do("all")
	checkJSON(t, f.onlyJob()["paused"], true)
	checkFile(t, f.remote+"/first", "hello")
}

func TestWorkerTwoWayStartsFromRemote(t *testing.T) {
	f := newDriveFixture(t)
	f.do("add", cliJSON(f.job("Two-way")))
	testWrite(t, f.remote+"/first", "remote")
	f.do("all")
	checkFile(t, f.local+"/first", "remote")
	if f.onlyJob()["waiting"] == true {
		t.Fatal("still waiting after remote files appeared")
	}
	testWrite(t, f.remote+"/next", "later")
	f.do("all")
	checkFile(t, f.local+"/next", "later")
}

func TestWorkerTwoWayBothSidesRequireReview(t *testing.T) {
	f := newDriveFixture(t)
	f.do("add", cliJSON(f.job("Two-way")))
	testWrite(t, f.local+"/a", "here")
	testWrite(t, f.remote+"/b", "there")
	f.do("all")
	job := f.onlyJob()
	if job["paused"] != true || job["failed"] != true || job["waiting"] != true {
		t.Fatalf("unreviewed merge not paused: %v", job)
	}
	checkMissing(t, f.remote+"/a", f.local+"/b")
	meta := f.checkLatest("Two-way", "both")
	checkJSON(t, job["reason"], "both")
	checkJSON(t, f.state().History, [][]any{{job["last"], "local", false, firstID, "firsttest", meta}})
	f.do("run", cliJSON([]any{job, []string{}, false}))
	checkFile(t, f.remote+"/a", "here")
	checkFile(t, f.local+"/b", "there")
	if f.onlyJob()["waiting"] == true {
		t.Fatal("still waiting after reviewed merge")
	}
}

func TestWorkerTwoWayMissingRemoteIsNotEmpty(t *testing.T) {
	f := newDriveFixture(t)
	mustTest(t, os.Remove(f.remote))
	f.do("add", cliJSON(f.job("Two-way")))
	job := f.onlyJob()
	if job["paused"] != true || job["failed"] != true || job["waiting"] == true {
		t.Fatalf("missing remote should pause: %v", job)
	}
	checkMissing(t, f.remote)
	checkJSON(t, job["reason"], "listing")
	f.checkLatest("Two-way", "listing")
}

func TestWorkerTwoWayDeletionRequiresReview(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Two-way")
	job["versions"] = true
	// A single deletion is below the reviewed limit but above the unattended one.
	for n := 0; n < 21; n++ {
		testWrite(t, fmt.Sprintf("%s/%d", f.local, n), "original")
	}
	f.do("add", cliJSON(job))
	checkJSON(t, f.onlyJob()["ready"], true)
	success := f.onlyJob()["last"]
	mustTest(t, os.Remove(f.local+"/1"))
	f.do("all")
	blocked := f.onlyJob()
	if blocked["paused"] != true || blocked["blocked"] != true || blocked["failed"] != true {
		t.Fatalf("unattended deletion not blocked: %v", blocked)
	}
	checkJSON(t, blocked["last_success"], success)
	checkJSON(t, blocked["reason"], "deletions")
	f.checkLatest("Two-way", "deletions")
	checkFile(t, f.remote+"/1", "original")
	_ = worker("resume", firstID)
	checkJSON(t, f.onlyJob(), blocked)
	f.do("run", cliJSON([]any{blocked, []string{}, true}))
	reviewed := f.onlyJob()
	if reviewed["paused"] != true || reviewed["failed"] != false || reviewed["blocked"] == true {
		t.Fatalf("unexpected post-review state: %v", reviewed)
	}
	checkJSON(t, reviewed["last_success"], reviewed["last"])
	checkJSON(t, reviewed["reason"], nil)
	f.checkLatest("Two-way", "")
	checkMissing(t, f.remote+"/1")
	checkVersions(t, f.home+"/first/"+archiveName+"/"+firstID, "1", "original")
	f.do("resume", firstID)
	mustTest(t, os.Remove(f.remote+"/2"))
	f.do("all")
	checkJSON(t, f.onlyJob()["blocked"], true)
	checkFile(t, f.local+"/2", "original")
}

func TestWorkerTwoWayFiltersLocalVersionsAndStaleRun(t *testing.T) {
	f := newDriveFixture(t)
	// Bisync refuses edits to the entire tree; keep one file unchanged.
	testWrite(t, f.local+"/stable", "unchanged")
	testWrite(t, f.local+"/a", "original")
	past := time.Now().Add(-time.Hour)
	mustTest(t, os.Chtimes(f.local+"/a", past, past))
	testWrite(t, f.local+"/cache.tmp", "ignore")
	f.do("add", cliJSON(f.job("Two-way")))
	old := f.onlyJob()
	mustTest(t, os.Remove(f.local+"/cache.tmp"))
	filters := []string{"*.tmp", ".git/**"}
	f.do("run", cliJSON([]any{old, filters, true}))
	current := f.onlyJob()
	if baseline, _ := current["baseline"].(string); baseline == "" || current["ready"] != true {
		t.Fatalf("no fresh baseline after filter change: %v", current)
	}
	checkJSON(t, current["exclude"], filters)
	checkFile(t, f.remote+"/cache.tmp", "ignore")
	checkMissing(t, f.local+"/cache.tmp")
	testWrite(t, f.remote+"/a", "replacement data")
	testWrite(t, f.remote+"/skip.tmp", "ignore")
	f.do("all")
	checkFile(t, f.local+"/a", "replacement data")
	checkMissing(t, f.local+"/skip.tmp")
	checkVersions(t, f.base+"/versions/"+firstID, "a", "original")
	before := f.snapshot()
	_ = worker("run", cliJSON([]any{old, []string{}, false}))
	checkFile(t, f.base+"/state.json", before)
}

func TestWorkerLegacyBindingNeverFallsBack(t *testing.T) {
	f := newDriveFixture(t)
	legacy := f.job("Two-way")
	delete(legacy, "account")
	legacy["ready"], legacy["baseline"], legacy["versions"] = true, secondID, true
	// No gdrive remote is configured; switching must retain the binding and old history.
	history := [][]any{{1700000000, "local", true, firstID}}
	testWrite(t, f.base+"/state.json", cliJSON(testObject{"jobs": []any{legacy}, "history": history}))
	f.do("switch", cliJSON(f.second))
	checkJSON(t, f.state().Account, f.second)
	checkJSON(t, f.state().History, history)
	legacy["account"] = testObject{"name": "gdrive", "type": "drive"}
	checkJSON(t, f.onlyJob(), legacy)
	testWrite(t, f.local+"/file", "private")
	f.do("due")
	paused := f.onlyJob()
	checkJSON(t, paused["account"], legacy["account"])
	if paused["failed"] != true || paused["paused"] != true {
		t.Fatalf("unconfigured legacy remote did not pause: %v", paused)
	}
	checkMissing(t, f.remote+"/file", f.other+"/file")
}

func TestWorkerUnavailableAccountNeverFallsBack(t *testing.T) {
	for _, account := range []testObject{{"name": "missing", "type": "alias"}, {"name": "firsttest", "type": "drive"}} {
		t.Run(account["name"].(string), func(t *testing.T) {
			f := newDriveFixture(t)
			job := f.job("Backup")
			job["ready"], job["account"] = true, account
			f.seed(job)
			f.do("switch", cliJSON(f.second))
			testWrite(t, f.local+"/file", "private")
			f.do("due")
			paused := f.onlyJob()
			checkJSON(t, paused["account"], account)
			if paused["failed"] != true || paused["paused"] != true {
				t.Fatalf("unavailable remote did not pause: %v", paused)
			}
			checkMissing(t, f.remote+"/file", f.other+"/file")
			checkJSON(t, paused["reason"], "remote")
			checkJSON(t, paused["last"], 0)
			checkJSON(t, paused["last_success"], nil)
			f.checkLatest("Backup", "remote")
			if h := f.state().History; len(h) != 1 || h[0][4] != account["name"] {
				t.Fatalf("expected one failure for the bound account, got %v", h)
			}
		})
	}
}

func TestWorkerAllAndDueRemoteIsolation(t *testing.T) {
	f := newDriveFixture(t)
	first := f.job("Backup")
	first["ready"] = true
	f.seed(first)
	f.do("switch", cliJSON(f.second))
	source := f.home + "/second-local"
	mustTest(t, os.Mkdir(source, 0700))
	second := f.job("Backup")
	second["account"], second["id"], second["versions"] = f.second, secondID, true
	second["local"], second["identity"] = source, testIdentity(t, source)
	testWrite(t, f.local+"/doc", "first")
	testWrite(t, source+"/doc", "second")
	f.do("add", cliJSON(second))
	testWrite(t, source+"/doc", "second update")
	f.do("all")
	checkMissing(t, f.remote+"/doc")
	checkFile(t, f.other+"/doc", "second update")
	checkVersions(t, f.home+"/second/"+archiveName+"/"+secondID, "doc", "second")
	f.do("due")
	checkFile(t, f.remote+"/doc", "first")
	testWrite(t, f.local+"/doc", "first update")
	testWrite(t, source+"/later", "later")
	f.do("all", cliJSON(f.first))
	checkFile(t, f.remote+"/doc", "first update")
	checkMissing(t, f.other+"/later")
	checkJSON(t, f.state().Account, f.second)
}

func TestWorkerOnceUsesSelectedAccountAndIgnoresExisting(t *testing.T) {
	f := newDriveFixture(t)
	testWrite(t, f.local+"/doc", "selected")
	testWrite(t, f.local+"/other", "do not replace")
	testWrite(t, f.other+"/other", "keep")
	f.do("once", "Upload", f.local, "remote", cliJSON(f.second), uploadReview(t, f.local, "folder"))
	checkMissing(t, f.remote+"/doc")
	checkFile(t, f.other+"/other", "keep")
	f.do("once", "Download", f.home+"/download", "remote", cliJSON(f.second))
	checkFile(t, f.home+"/download/doc", "selected")
	s := f.state()
	if len(s.History) != 2 || len(s.Jobs) != 0 {
		t.Fatalf("unexpected once state: %+v", s)
	}
	for i, event := range s.History {
		if len(event) != 6 || event[2] != true || event[3] != "manual" || event[4] != "secondtest" {
			t.Fatalf("unexpected once event: %v", event)
		}
		checkJSON(t, event[5].(testObject)["mode"], []string{"Download", "Upload"}[i])
	}
	if s.History[0][5].(testObject)["log"] == s.History[1][5].(testObject)["log"] {
		t.Fatal("manual transfers must not share a log")
	}
}

func TestWorkerMappingBoundaries(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"] = true
	f.seed(job)
	before := f.snapshot()
	other := f.home + "/other"
	for _, path := range []string{other, f.local + "/child", f.home + "/.hidden"} {
		mustTest(t, os.Mkdir(path, 0700))
	}
	for _, tc := range []struct {
		local, remote string
		account       testObject
	}{
		{other, "", f.first}, {other, "../x", f.first}, {other, "x/", f.first},
		{other, "remote", f.first}, {other, "REMOTE/child", f.first},
		{other, "omarchy drive versions/test", f.first},
		{f.local, "unrelated", f.second}, {f.local + "/child", "another", f.first},
		{f.home + "/.hidden", "another", f.first}, {f.home, "another", f.first},
	} {
		candidate := f.job("Backup")
		candidate["id"], candidate["local"], candidate["identity"] = secondID, tc.local, testIdentity(t, tc.local)
		candidate["remote"], candidate["account"] = tc.remote, tc.account
		if worker("add", cliJSON(candidate)) == nil {
			t.Fatalf("accepted unsafe mapping: %v", candidate)
		}
		checkFile(t, f.base+"/state.json", before)
	}
}

func TestWorkerReplacedLocalFolder(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	mustTest(t, os.Rename(f.local, f.home+"/original"))
	mustTest(t, os.Mkdir(f.local, 0700))
	testWrite(t, f.local+"/private", "not selected")
	if _, err := preview("add", cliJSON(job)); err == nil {
		t.Fatal("preview accepted replaced local folder")
	}
	if worker("add", cliJSON(job)) == nil {
		t.Fatal("add accepted replaced local folder")
	}
	checkJSON(t, f.state().Jobs, []any{})
	job["ready"] = true
	f.seed(job)
	f.do("due")
	paused := f.onlyJob()
	if paused["paused"] != true || paused["failed"] != true {
		t.Fatalf("replaced folder did not pause: %v", paused)
	}
	checkMissing(t, f.remote+"/private")
	checkJSON(t, paused["reason"], "local")
	checkJSON(t, paused["last"], 0)
	f.checkLatest("Backup", "local")
	checkJSON(t, len(f.state().History), 1)
}

func TestWorkerInvalidRequestsLeaveStateUnchanged(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"] = true
	f.seed(job)
	testWrite(t, f.local+"/file", "should not transfer")
	before := f.snapshot()
	for _, request := range [][]string{
		{"unknown"}, {"add", "{"}, {"run", "[]"},
		{"switch", `{"name":":local:","type":"local"}`},
		{"settings", cliJSON([]any{job, "Backup", 5})},
		{"settings", cliJSON([]any{job, "Unknown", 0})},
		{"run", cliJSON([]any{job, []string{"bad\npattern"}, true})},
		{"run", cliJSON([]any{job, []string{strings.Repeat("x", 257)}, false})},
		{"run", cliJSON([]any{job, []string{}, "true"})},
	} {
		if worker(request[0], request[1:]...) == nil {
			t.Fatalf("accepted invalid request: %q", request)
		}
		checkFile(t, f.base+"/state.json", before)
	}
	checkMissing(t, f.remote+"/file", f.home+"/systemctl.log")
}

func TestWorkerBusyLock(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"] = true
	f.seed(job)
	testWrite(t, f.local+"/file", "busy")
	before := f.snapshot()
	lock, err := os.OpenFile(f.base+"/lock", os.O_RDWR, 0600)
	mustTest(t, err)
	defer lock.Close()
	mustTest(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	_ = worker("due")
	checkMissing(t, f.home+"/notify-send.log")
	_ = worker("pause", firstID)
	if testRead(t, f.home+"/notify-send.log") == "" {
		t.Fatal("interactive busy request did not notify")
	}
	if _, err := preview("run", cliJSON([]any{job, []string{}, false})); err == nil {
		t.Fatal("preview not blocked by worker lock")
	}
	checkFile(t, f.base+"/state.json", before)
	checkMissing(t, f.remote+"/file")
	mustTest(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_UN))
	f.do("due")
	checkFile(t, f.remote+"/file", "busy")
}

func TestWorkerInterruptedTransferPausesBeforeRetry(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"] = true
	testWrite(t, f.local+"/file", "interrupted")
	testWrite(t, f.base+"/state.json", cliJSON(testObject{
		"account": f.first, "jobs": []any{job}, "history": []any{},
		"active": "firsttest:local", "active_id": firstID, "progress": "50%",
	}))
	_ = worker("all")
	paused := f.onlyJob()
	if paused["paused"] != true || paused["failed"] != true {
		t.Fatalf("interrupted transfer did not pause: %v", paused)
	}
	checkMissing(t, f.remote+"/file")
	checkJSON(t, paused["reason"], "interrupted")
	checkJSON(t, paused["last"], 0)
	f.checkLatest("Backup", "interrupted")
	checkJSON(t, len(f.state().History), 1)
}
