package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFolioMountBinding(t *testing.T) {
	f := newDriveFixture(t)
	config := f.home + "/rclone.conf"
	a := Account{Name: "Work", Type: "drive"}
	const remote = "[Work]\ntype = drive\nroot_folder_id = demo\n"
	testWrite(t, config, remote)
	testWrite(t, config+".other", remote)
	redacted, err := configBinding(config, a)
	mustTest(t, err)
	binding := mountLinkBinding(config, a, redacted)
	if !linkDigest.MatchString(binding) || mountLinkBinding(config+".other", a, redacted) == binding {
		t.Fatal("missing configuration path binding")
	}
	testWrite(t, config, strings.Replace(remote, "demo", "other", 1))
	if mountLinkBinding(config, a, redacted) == binding {
		t.Fatal("failed to detect new root")
	}
	testWrite(t, config, remote+"team_drive = shared\n")
	if got := mountLinkBinding(config, a, redacted); got == "" || got == binding {
		t.Fatal("failed to distinguish shared drive")
	}
	testWrite(t, config, "[Work]\ntype = alias\n")
	if mountLinkBinding(config, a, redacted) != "" {
		t.Fatal("accepted a different backend")
	}
	mustTest(t, os.Remove(config))
	if mountLinkBinding(config, a, redacted) != "" {
		t.Fatal("accepted a missing remote")
	}
	testWrite(t, f.home+"/bin/systemctl", "#!/bin/sh\nprintf '%s\\n' 'Omarchy Drive: "+cliJSON(a)+"'\n")
	if got := describeMount(mountRecord{Source: "fixture"}); got.Account != a || got.LinkBinding != "" {
		t.Fatal("legacy mount description not preserved")
	}
	d := mountDescription{Account: a, LinkBinding: binding}
	testWrite(t, f.home+"/bin/systemctl", "#!/bin/sh\nprintf '%s\\n' 'Omarchy Drive: "+cliJSON(d)+"'\n")
	if got := describeMount(mountRecord{Source: "fixture"}); got != d {
		t.Fatal("service binding was not preserved")
	}
}

func TestFolioMountIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := Account{Name: "Work", Type: "drive"}
	m := mountRecord{Path: home + "/Cloud/Work", MountID: "18", Source: "mount-token", Device: "0:18", Owned: true, ReadOnly: true}
	path := m.Path + "/folder/file"
	if got, ok := linkMount(path, []mountRecord{m}); !ok || got != m || !validLinkMount(m, a, []mountRecord{m}) {
		t.Fatal("managed mount rejected")
	}
	if _, ok := linkMount(m.Path+"shop/file", []mountRecord{m}); ok {
		t.Fatal("sibling matched")
	}
	for _, other := range []mountRecord{m, {Path: m.Path}, {Path: m.Path + "/folder"}, {Path: home + "/Cloud"}, {Path: "/alias", Device: m.Device}, {Path: "/alias", Source: m.Source}} {
		if validLinkMount(m, a, []mountRecord{m, other}) {
			t.Fatal("accepted ambiguous mount", other)
		}
	}
	for _, other := range []Account{{Name: "Other", Type: "drive"}, {Name: "Work", Type: "alias"}} {
		if validLinkMount(m, other, []mountRecord{m}) {
			t.Fatal("accepted wrong account")
		}
	}
	changed := m
	changed.MountID = "19"
	if validLinkMount(m, a, []mountRecord{changed}) {
		t.Fatal("accepted replacement mount")
	}
}

func TestFolioMountPin(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/file"
	testWrite(t, path, "fixture")
	records, err := mountedFilesystems()
	mustTest(t, err)
	var m mountRecord
	for _, r := range records {
		if uploadContains(r.Path, dir) && len(r.Path) > len(m.Path) {
			m = r
		}
	}
	file, info, err := pinMountedFile(path, m)
	mustTest(t, err)
	defer file.Close()
	if info.Size() != 7 {
		t.Fatal("wrong size")
	}
	if _, err := file.Read(make([]byte, 1)); err == nil {
		t.Fatal("mounted file opened for content")
	}
	mustTest(t, os.Symlink(path, dir+"/shortcut"))
	mustTest(t, os.Symlink(dir, dir+"/alias"))
	for _, bad := range []string{dir + "/shortcut", dir + "/alias/file", dir} {
		if _, _, err := pinMountedFile(bad, m); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	m.MountID = "wrong"
	if _, _, err := pinMountedFile(path, m); err == nil {
		t.Fatal("wrong mount")
	}
}

func TestFolioMountCache(t *testing.T) {
	path := t.TempDir()
	socket := cacheReplies(t, idleCacheReply, `{"queue":[]}`)
	mustTest(t, checkLinkCache(path, socket))
	for _, busy := range []writableRC{cacheReplies(t, idleCacheReply, `{"queue":[{}]}`), cacheReplies(t, strings.Replace(idleCacheReply, `"uploadsInProgress":0`, `"uploadsInProgress":1`, 1), `{"queue":[]}`), writableRC(path + "/absent")} {
		if checkLinkCache(path, busy) != errLinkWrites {
			t.Fatal("accepted busy or unavailable session")
		}
	}
	for _, name := range []string{"vfs", "vfsMeta"} {
		mustTest(t, os.Mkdir(filepath.Join(path, name), 0700))
	}
	testWrite(t, path+"/vfs/doc", "one")
	if checkLinkCache(path, socket) != errLinkWrites {
		t.Fatal("accepted orphaned cache file")
	}
	raw := `{"Size":3,"ModTime":"2026-01-01T00:00:00Z","ATime":"2026-01-01T00:00:00Z","Fingerprint":"a","Rs":null,"Dirty":true}`
	testWrite(t, path+"/vfsMeta/doc", raw)
	if checkLinkCache(path, socket) != errLinkWrites {
		t.Fatal("accepted unqueued dirty file")
	}
	testWrite(t, path+"/vfsMeta/doc", strings.Replace(raw, "true", "false", 1))
	mustTest(t, checkLinkCache(path, socket))
}

func TestFolioMountListings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	// No local rclone hash, transfer, public link, or other command is permitted.
	mustTest(t, os.WriteFile(home+"/rclone", []byte(`#!/bin/sh
[ "$1:$2" = lsjson:Work: ] || exit 1
case "$*" in *--no-modtime*|*--drive-trashed-only*|*--drive-skip-shortcuts*) exit 1;; esac
if [ -f "$HOME/first" ]; then
  /usr/bin/mv "$HOME/first" "$HOME/used"
  exec /usr/bin/cat "$HOME/used"
fi
exec /usr/bin/cat "$HOME/second"
`), 0700))
	testWrite(t, home+"/file", "contents")
	info, err := os.Stat(home + "/file")
	mustTest(t, err)
	a := Account{Name: "Work", Type: "drive"}
	stamp := info.ModTime().UTC().Format(time.RFC3339Nano)
	hash := strings.Repeat("a", 64)
	entries := []linkEntry{{Path: "folder", ID: "dir", IsDir: true}, {Path: "folder/file", ID: "object", Size: 8, ModTime: stamp, Hashes: map[string]string{"sha256": hash}}}
	raw := cliJSON(entries)
	lookup := func(next string) (string, error) {
		testWrite(t, home+"/first", raw)
		testWrite(t, home+"/second", next)
		return mountedRemoteID(context.Background(), a, "folder/file", info)
	}
	if id, err := lookup(raw); err != nil || id != "object" {
		t.Fatal(id, err)
	}
	for _, bad := range []string{
		`[]`, cliJSON(append(entries, entries[0])), cliJSON(append(entries, entries[1])),
		strings.Replace(raw, "object", "other", 1),
		strings.Replace(raw, "dir", "changed", 1),
		strings.Replace(raw, "object", `obj\tshortcut`, 1),
		strings.Replace(raw, stamp, "", 1),
		strings.Replace(raw, stamp, info.ModTime().Add(time.Second).UTC().Format(time.RFC3339Nano), 1),
		strings.Replace(raw, hash, strings.Repeat("b", 64), 1),
		strings.Replace(raw, `"Size":8`, `"Size":9`, 1),
		strings.Replace(raw, `"IsDir":false`, `"IsDir":null`, 1),
	} {
		if id, err := lookup(bad); err == nil || id != "" {
			t.Fatalf("accepted changed listing: %s", bad)
		}
	}
}
