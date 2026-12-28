package main

import (
	"context"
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
  lsjson:"$HOME/local")
    if [ ! -d "$HOME/substitute" ]; then exec "$HOME/bin/rclone-local" "$@"; fi
    set -e
    parent="$HOME/local/Notes [1]"
    /usr/bin/mv "$parent" "$HOME/original"
    /usr/bin/mv "$HOME/substitute" "$parent"
    "$HOME/bin/rclone-local" "$@"
    /usr/bin/mv "$parent" "$HOME/substitute"
    /usr/bin/mv "$HOME/original" "$parent"
    echo done > "$HOME/restored";;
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

func TestPinnedLinkDigest(t *testing.T) {
	data := strings.Repeat("abc", 100000)
	path := t.TempDir() + "/file"
	testWrite(t, path, data)
	file, err := os.Open(path)
	mustTest(t, err)
	defer file.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pinnedLinkDigest(ctx, file, 1); err != context.Canceled {
		t.Fatalf("cancelled read: %v", err)
	}
	for _, size := range []int{0, len(data)} {
		digest, err := pinnedLinkDigest(context.Background(), file, int64(size))
		mustTest(t, err)
		if digest != fmt.Sprintf("%x", sha256.Sum256([]byte(data[:size]))) {
			t.Fatalf("wrong digest for %d bytes", size)
		}
	}
	if _, err := pinnedLinkDigest(context.Background(), file, 1); err == nil {
		t.Fatal("accepted a short read")
	}
}

func TestFolioLinkParentSwap(t *testing.T) {
	f, path, _ := folioFixture(t)
	// The remote matches only the temporary replacement. Renaming the
	// parent back leaves the selected file's identity and ctime intact.
	mustTest(t, os.Mkdir(f.home+"/substitute", 0700))
	mustTest(t, os.Rename(path, f.home+"/substitute/draft ? * {a,b} #.txt"))
	testWrite(t, path, "another")
	before, err := os.Stat(path)
	mustTest(t, err)
	result := folioLink([]string{path})
	checkFile(t, f.home+"/restored", "done\n")
	checkFile(t, path, "another")
	after, err := os.Stat(path)
	mustTest(t, err)
	if uploadToken(path, before) != uploadToken(path, after) {
		t.Fatal("fixture changed the selected file")
	}
	if len(result) != 1 || result["error"] != errLinkChanged.Error() {
		t.Fatalf("link for a substituted file: %v", result)
	}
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
