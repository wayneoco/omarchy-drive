package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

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
