package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestDialogLocalFolder(t *testing.T) {
	f := newDriveFixture(t)
	path := f.home + "/Notes #1?"
	mustTest(t, os.Rename(f.local, path))
	f.local = path
	f.seed(f.job("Backup"))
	link, err := request([]string{"folder", firstID})
	mustTest(t, err)
	checkJSON(t, link, "file://"+f.home+"/Notes%20%231%3F")
	mustTest(t, os.Rename(path, f.home+"/previous"))
	mustTest(t, os.Mkdir(path, 0700))
	for _, id := range []string{firstID, "https://invalid.example"} {
		if _, err := request([]string{"folder", id}); err == nil {
			t.Fatal("opened a replaced or unknown mapping")
		}
	}
}

func TestDialogLogTail(t *testing.T) {
	f := newDriveFixture(t)
	log := f.base + "/run-sample.log"
	testWrite(t, log, "old"+strings.Repeat("x", 24000))
	text, err := request([]string{"log", "run-sample"})
	mustTest(t, err)
	if text != strings.Repeat("x", 24000) {
		t.Fatal("expected bounded tail")
	}
	mustTest(t, os.Symlink(log, f.base+"/shortcut.log"))
	for _, id := range []string{"shortcut", "missing", "../outside"} {
		if _, err := request([]string{"log", id}); err == nil {
			t.Fatalf("unexpected log read: %s", id)
		}
	}
}

func TestDialogRemoteBrowser(t *testing.T) {
	f := newDriveFixture(t)
	account := cliJSON(f.first)
	query := func(args ...string) any {
		t.Helper()
		data, err := request(args)
		mustTest(t, err)
		return data
	}
	query("mkdir", account, "remote/Cloud notes")
	testWrite(t, f.remote+"/notes.txt", "example")
	for _, scope := range []string{"dirs", "all"} {
		var rows []struct {
			Name  string
			IsDir bool
		}
		mustTest(t, json.Unmarshal(query("list", account, "remote", scope).(json.RawMessage), &rows))
		files := map[string]bool{}
		for _, r := range rows {
			files[r.Name] = r.IsDir
		}
		want := map[string]bool{"Cloud notes": true}
		if scope == "all" {
			want["notes.txt"] = false
		}
		checkJSON(t, files, want)
	}
	for _, args := range [][]string{{"mkdir", account, "../unsafe"}, {"list", account, "/", "all"}, {"list", `{"name":"firsttest","type":"drive"}`, "", "all"}, {"log", "../state"}} {
		if _, err := request(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	checkMissing(t, f.other+"/Cloud notes")
}

func TestDialogPreviewUsesOriginalIdentity(t *testing.T) {
	f := newDriveFixture(t)
	snapshot := f.snapshot()
	testWrite(t, f.local+"/report", "example")
	value, err := request([]string{"draft", cliJSON(testObject{"account": f.first, "local": f.local, "remote": "remote", "mode": "Backup", "minutes": 0})})
	mustTest(t, err)
	var draft testObject
	mustTest(t, json.Unmarshal([]byte(cliJSON(value)), &draft))
	ids := testIdentity(t, f.local)
	checkJSON(t, draft["identity"], []string{strconv.FormatUint(ids[0], 10), strconv.FormatUint(ids[1], 10)})
	draft["versions"], draft["exclude"] = true, []string{}
	args := []string{"preview", "add", cliJSON(draft)}
	text, err := request(args)
	mustTest(t, err)
	if !strings.Contains(text.(string), "report") {
		t.Fatal("expected pending file in preview")
	}
	checkMissing(t, f.remote+"/report")
	mustTest(t, os.Rename(f.local, f.local+"-old"))
	mustTest(t, os.Mkdir(f.local, 0700))
	if _, err := request(args); err == nil {
		t.Fatal("preview accepted a replaced folder")
	}
	checkJSON(t, f.snapshot(), snapshot)
}

func TestRemoteOverlapUnicode(t *testing.T) {
	if !remoteOverlap("Straße/Notes", "STRASSE") || remoteOverlap("Straße/Notes", "STRASSEN") {
		t.Fatal("remote overlap must compare complete case-folded path components")
	}
}
