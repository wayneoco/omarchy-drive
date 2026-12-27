package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRemoteVersionRecheckRequiresSameID(t *testing.T) {
	f := newDriveFixture(t)
	root := "firsttest:" + versionArchive + "/" + firstID
	archive := f.home + "/first/" + versionArchive + "/" + firstID + "/" + restoreStamp
	mustTest(t, os.MkdirAll(archive, 0700))
	testWrite(t, archive+"report", "contents")
	entries, err := listRemoteVersions(root)
	mustTest(t, err)
	entry := entries[0]
	mustTest(t, recheckRemoteVersion(root, entry))
	entry.ID += "-previous"
	if !errors.Is(recheckRemoteVersion(root, entry), errVersionChanged) {
		t.Fatal("accepted a different object with the same path, size and modification time")
	}
}

func TestListVersions(t *testing.T) {
	f := newDriveFixture(t)
	s := &workerState{dir: f.base, Account: &Account{Name: "secondtest", Type: "alias"}}
	j := &mapping{ID: firstID, Account: Account{Name: "firsttest", Type: "alias"}}
	const older = "20240229T000000Z-a1b2c3d4"
	const newer = "20250101T000000Z-12345678"
	for _, side := range []string{"local", "remote"} {
		t.Run(side, func(t *testing.T) {
			root := f.base + "/versions/" + firstID
			want := root
			if side == "remote" {
				root = f.home + "/first/" + archiveName + "/" + firstID
				want = "firsttest:" + archiveName + "/" + firstID
			}
			got, err := versionRoot(s, j, side)
			mustTest(t, err)
			checkJSON(t, got, want)
			entries, err := listVersions(s, j, side)
			mustTest(t, err)
			checkJSON(t, entries, []versionEntry{})
			checkMissing(t, root)

			write := func(path string) {
				mustTest(t, os.MkdirAll(filepath.Dir(path), 0700))
				testWrite(t, path, "old")
			}
			write(filepath.Dir(root) + "/" + secondID + "/" + newer + "/elsewhere")
			for _, name := range []string{"top", "unrelated/doc", "20250229T000000Z-0123abcd/doc", "20250101T000000Z-nothex00/doc", "20250101T000000Z/doc", "20250101T000001Z-aaaaaaaa"} {
				write(root + "/" + name)
			}
			var expected []versionEntry
			for i, path := range []string{newer + "/a b/notes [1].txt", newer + "/z", older + "/α"} {
				name := root + "/" + path
				write(name)
				// Listing order is based on the archive stamp, not file mtime.
				modified := time.Date(2020+i, 6, 2, 3, 4, 5, 123456789, time.UTC)
				mustTest(t, os.Chtimes(name, modified, modified))
				entry := versionEntry{Path: path, Size: 3, Modified: modified.Format(time.RFC3339Nano)}
				if side == "local" {
					id := testIdentity(t, name)
					entry.ID = fmt.Sprintf("%d:%d", id[0], id[1])
				}
				expected = append(expected, entry)
			}
			mustTest(t, syscall.Mkfifo(root+"/"+newer+"/fifo", 0600))
			mustTest(t, os.Symlink(root+"/"+older, root+"/"+newer+"/link-dir"))
			mustTest(t, os.Symlink(root+"/"+older+"/α", root+"/"+newer+"/link-file"))
			mustTest(t, os.Symlink(root+"/"+older, root+"/20251001T000000Z-abcdef12"))
			entries, err = listVersions(s, j, side)
			mustTest(t, err)
			checkJSON(t, entries, expected)
			mustTest(t, os.Rename(root, root+"-moved"))
			mustTest(t, os.Symlink(root+"-moved", root))
			entries, err = listVersions(s, j, side)
			if side == "local" {
				if err == nil {
					t.Fatal("accepted a symlinked local mapping root")
				}
			} else {
				mustTest(t, err)
				checkJSON(t, entries, []versionEntry{})
			}
		})
	}
}

func TestListLocalVersionsLimit(t *testing.T) {
	s := &workerState{dir: t.TempDir()}
	j := &mapping{ID: firstID}
	root, err := versionRoot(s, j, "local")
	mustTest(t, err)
	// Fill multiple readdir batches with long relative paths, not large files.
	prefix := "20250101T000000Z-12345678/" + strings.Repeat(strings.Repeat("x", 200)+"/", 12)
	mustTest(t, os.MkdirAll(filepath.Join(root, prefix), 0700))
	for i := 0; i <= versionListLimit/len(prefix); i++ {
		testWrite(t, fmt.Sprintf("%s/%s%d", root, prefix, i), "")
	}
	entries, err := listVersions(s, j, "local")
	if entries != nil || !errors.Is(err, errVersionListLarge) {
		t.Fatalf("got %d entries and %v, want size error without partial results", len(entries), err)
	}
}

func TestVersionRootValidation(t *testing.T) {
	f := newDriveFixture(t)
	s := &workerState{dir: f.base}
	j := &mapping{ID: firstID, Account: Account{Name: "firsttest", Type: "drive"}}
	for _, side := range []string{"remote", "both", ""} {
		if _, err := versionRoot(s, j, side); err == nil {
			t.Fatalf("accepted changed binding or invalid side %q", side)
		}
	}
	mustTest(t, os.Symlink(f.local, f.base+"/versions"))
	if _, err := versionRoot(s, j, "local"); err == nil {
		t.Fatal("followed symlinked archive parent")
	}
	for _, id := range []string{"..", "x/y", "*"} {
		j.ID = id
		if _, err := versionRoot(&workerState{dir: f.local}, j, "local"); err == nil {
			t.Fatalf("accepted invalid archive ID %q", id)
		}
	}
}

func TestRemoteVersionEntries(t *testing.T) {
	const archive = "Omarchy Drive Versions/abc"
	const stamp = "20250101T000000Z-aa22dd88"
	const file = `{"Path":"` + archive + `/` + stamp + `/doc","IsDir":false,"Size":0,"ModTime":"2025-01-01T00:00:00+01:00","ID":"object-id"}`
	const dir = `{"Path":"` + archive + `","IsDir":true}`
	rows := []string{dir, file}
	for _, name := range []string{"../doc", "a/./doc", "/abs", `sub\\doc`, `bad\ndoc`} {
		rows = append(rows, strings.Replace(file, "/doc", "/"+name, 1))
	}
	got, err := remoteVersionEntries([]byte("["+strings.Join(rows, ",")+"]"), archive)
	mustTest(t, err)
	checkJSON(t, got, []versionEntry{{Path: stamp + "/doc", Size: 0, Modified: "2024-12-31T23:00:00Z", ID: "object-id"}})
	unknown := strings.Replace(file, `"Size":0`, `"Size":-1`, 1)
	got, err = remoteVersionEntries([]byte("["+unknown+"]"), archive)
	mustTest(t, err)
	if len(got) != 1 || got[0].Size != -1 {
		t.Fatalf("lost unknown size: %v", got)
	}
	for _, raw := range []string{
		"null", "[", "[{}]",
		"[" + dir + "," + dir + "]",
		"[" + file + "," + strings.Replace(file, "object-id", "other", 1) + "]",
		"[" + strings.Replace(file, `"Size":0`, `"Size":-2`, 1) + "]",
	} {
		if _, err := remoteVersionEntries([]byte(raw), archive); err == nil {
			t.Fatalf("accepted malformed or ambiguous listing %s", raw)
		}
	}
}

func TestListRemoteVersionsErrors(t *testing.T) {
	f := newDriveFixture(t)
	s := &workerState{dir: f.base}
	j := &mapping{ID: firstID, Account: Account{Name: "firsttest", Type: "alias"}}
	// Remove the fixture symlink before replacing rclone with a failing command.
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Remove(bin))
	const stub = `#!/bin/sh
if [ "$1" = listremotes ]; then
    printf '%s' '[{"name":"firsttest","type":"alias"}]'
    exit 0
fi
`
	oversized := fmt.Sprintf("printf '%%0%dd' 0", versionListLimit+1)
	for _, script := range []string{"printf '[]'; exit 1", "printf 'null'", oversized} {
		mustTest(t, os.WriteFile(bin, []byte(stub+script+"\n"), 0700))
		entries, err := listVersions(s, j, "remote")
		if err == nil || entries != nil || script == oversized && !errors.Is(err, errVersionListLarge) {
			t.Fatalf("%q: got %v, %v", script, entries, err)
		}
	}
}
