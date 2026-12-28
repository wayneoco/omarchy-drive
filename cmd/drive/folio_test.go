package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Exercise actual rclone filtering on local files. Only the account listing
// and Google Drive metadata are fixtures. All other cloud commands fail.
func folioFixture(t *testing.T) (*driveFixture, string, []linkEntry) {
	t.Helper()
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["account"] = Account{Name: "Work", Type: "drive"}
	job["exclude"] = []string{"*.tmp", "/private/**"}
	f.seed(job)
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Rename(bin, bin+"-local"))
	mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
case "$1:$2" in
  listremotes:--json) echo '[{"name":"Work","type":"drive"}]';;
  config:file) printf 'Configuration file is stored at:\n%s\n' "$RCLONE_CONFIG";;
  lsjson:"$HOME/local") exec "$HOME/bin/rclone-local" "$@";;
  lsjson:Work:)
    printf '%s\n' "$@" >> "$HOME/query"
    if [ -n "$REPLACE" ]; then printf changed > "$REPLACE"; fi
    while IFS= read -r line; do printf '%s\n' "$line"; done < "$HOME/listing"
    if [ -n "$FAIL_LOOKUP" ]; then echo 'secret error' >&2; exit 1; fi;;
  *) echo unexpected >> "$HOME/unexpected"; exit 1;;
esac
`), 0700))
	name := "Notes [1]/draft ? * {a,b} #.txt"
	path := f.local + "/" + name
	mustTest(t, os.Mkdir(f.local+"/Notes [1]", 0700))
	testWrite(t, path, "content")
	entries := []linkEntry{{Path: "remote", ID: "root", IsDir: true}, {Path: "remote/Notes [1]", ID: "dir", IsDir: true}, {Path: "remote/" + name, ID: "File_ID-42", Size: 7, Hashes: map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256([]byte("content")))}}}
	testWrite(t, f.home+"/listing", cliJSON(entries)+"\n")
	t.Setenv("REPLACE", "")
	t.Setenv("FAIL_LOOKUP", "")
	t.Cleanup(func() { checkMissing(t, f.home+"/unexpected") })
	return f, path, entries
}

func rejectLink(t *testing.T, args ...string) {
	t.Helper()
	result := folioLink(args)
	if len(result) != 1 || result["error"] == "" || strings.Contains(result["error"], "secret") || strings.Contains(result["error"], os.Getenv("HOME")) {
		t.Fatalf("not a safe refusal: %v", result)
	}
}

func TestFolioLink(t *testing.T) {
	f, path, _ := folioFixture(t)
	before := f.snapshot()
	value, err := request([]string{"folio-link", path})
	mustTest(t, err)
	result := value.(map[string]string)
	if result["copy"] != "https://drive.google.com/open?id=File_ID-42" || !strings.Contains(result["notice"], "unchanged") {
		t.Fatal(result)
	}
	query := testRead(t, f.home+"/query")
	for _, arg := range []string{"lsjson\nWork:\n", "--drive-skip-shortcuts\n", "--hash-type=SHA256\n", `--filter=+ /remote/Notes \[1\]/draft \? \* \{a,b\} #.txt`} {
		if !strings.Contains(query, arg) {
			t.Fatalf("missing %q in %s", arg, query)
		}
	}
	if before != f.snapshot() {
		t.Fatal("link lookup changed Drive state")
	}
	checkFile(t, path, "content")
}

func TestFolioLinkLocalRefusals(t *testing.T) {
	f, path, _ := folioFixture(t)
	rejectLink(t)
	rejectLink(t, path, path)
	rejectLink(t, f.local)
	rejectLink(t, f.local+"/../local/file")
	mustTest(t, os.Mkdir(f.local+"/private", 0700))
	for _, name := range []string{"/private/notes.txt", "/excluded.tmp"} {
		testWrite(t, f.local+name, "content")
		rejectLink(t, f.local+name)
	}
	mustTest(t, os.Symlink(path, f.local+"/symlink"))
	rejectLink(t, f.local+"/symlink")
	mustTest(t, os.Link(path, f.local+"/hardlink"))
	rejectLink(t, path)
	mustTest(t, os.Remove(f.local+"/hardlink"))
	mustTest(t, withDriveLock(func() error { rejectLink(t, path); return nil }))
	job := f.onlyJob()
	testWrite(t, f.base+"/state.json", cliJSON(testObject{"jobs": []testObject{job}, "active_id": firstID, "history": []any{}}))
	before := f.snapshot()
	rejectLink(t, path)
	if before != f.snapshot() {
		t.Fatal("interruption consumed")
	}
	f.seed(job, job)
	rejectLink(t, path)
	f.seed(f.job("Backup"))
	rejectLink(t, path)
	job["identity"] = []uint64{1, 2}
	f.seed(job)
	rejectLink(t, path)
	checkMissing(t, f.home+"/query")
}

func TestFolioLinkRemoteRefusals(t *testing.T) {
	f, path, entries := folioFixture(t)
	for _, listing := range []any{entries[:2], entries[1:], append(entries, entries[0]), append(entries, entries[2]), "secret"} {
		testWrite(t, f.home+"/listing", cliJSON(listing)+"\n")
		rejectLink(t, path)
	}
	for _, change := range []func(*linkEntry){
		func(e *linkEntry) { e.Size++ },
		func(e *linkEntry) { e.Hashes = nil },
		func(e *linkEntry) { e.Hashes = map[string]string{"sha256": strings.Repeat("0", 64)} },
		func(e *linkEntry) { e.ID = "redirect&key=x" },
		func(e *linkEntry) { e.ID = "" },
		func(e *linkEntry) { e.IsDir = true },
	} {
		modified := append([]linkEntry(nil), entries...)
		change(&modified[2])
		testWrite(t, f.home+"/listing", cliJSON(modified)+"\n")
		rejectLink(t, path)
	}
	testWrite(t, f.home+"/listing", cliJSON(entries)+"\n")
	t.Setenv("FAIL_LOOKUP", "1")
	rejectLink(t, path)
	t.Setenv("FAIL_LOOKUP", "")
	t.Setenv("REPLACE", path)
	rejectLink(t, path)
	checkFile(t, path, "changed")
}
