package main

import (
	"os"
	"path/filepath"
	"testing"
)

const restoreStamp = "20250101T000000Z-1234abcd/"

func TestPlanRestoreDestination(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("RCLONE_CONFIG", home+"/custom/report")
	s := &workerState{dir: home + "/state", Jobs: []*mapping{{Local: home + "/sync"}, {Local: home + "/other", Paused: true}}}
	for _, path := range []string{"out/sub", "state/versions", "sync/sub", "other/sub", "config", "custom", ".hidden", "out/.hidden/sub", "out/bad\nname"} {
		mustTest(t, os.MkdirAll(home+"/"+path, 0700))
	}
	mustTest(t, os.Symlink(home+"/out", home+"/alias"))
	testWrite(t, home+"/file", "existing")
	entry := versionEntry{Path: restoreStamp + "notes/report"}
	for _, path := range []string{"", "out", home, filepath.Dir(home), home + "/out/../out", home + "/missing", home + "/file",
		home + "/alias", home + "/alias/sub", home + "/.hidden", home + "/out/.hidden/sub", home + "/out/bad\nname",
		s.dir, s.dir + "/versions", home + "/config", home + "/custom", home + "/sync", home + "/sync/sub", home + "/other/sub"} {
		if _, err := planRestore(s, entry, path); err == nil {
			t.Errorf("accepted destination %q", path)
		}
	}
	out := home + "/out"
	for _, name := range []string{"../outside", "bad\nname", "folder/", "/absolute", "./file"} {
		if _, err := planRestore(s, versionEntry{Path: restoreStamp + name}, out); err == nil {
			t.Errorf("accepted archive path %q", name)
		}
	}
	plan, err := planRestore(s, versionEntry{Path: restoreStamp + ".profile"}, out)
	mustTest(t, err)
	checkJSON(t, plan, restorePlan{Destination: out + "/recovered-.profile", Identity: testIdentity(t, out)})
	mustTest(t, os.Symlink(home+"/absent", out+"/report"))
	if _, err := planRestore(s, entry, out); err == nil {
		t.Fatal("accepted dangling destination symlink")
	}
}

func TestRestoreCopyLocalLinks(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Download"))
	s, err := readState()
	mustTest(t, err)
	out := f.home + "/out"
	mustTest(t, os.Mkdir(out, 0700))
	root := f.base + "/versions/" + firstID + "/" + restoreStamp
	mustTest(t, os.MkdirAll(root+"notes", 0700))
	testWrite(t, root+"notes/report", "private")
	entries, err := listVersions(s, s.Jobs[0], "local")
	mustTest(t, err)
	if len(entries) != 1 {
		t.Fatal(entries)
	}
	plan, err := planRestore(s, entries[0], out)
	mustTest(t, err)
	// Keep the original inode and metadata: only a no-follow walk will catch these.
	for _, name := range []string{"notes/report", "notes"} {
		path := root + name
		mustTest(t, os.Rename(path, path+"-original"))
		mustTest(t, os.Symlink(path+"-original", path))
		if restoreCopy(s, s.Jobs[0], "local", entries[0], plan) == nil {
			t.Fatalf("followed %q", name)
		}
		assertRestoreEmpty(t, out)
		mustTest(t, os.Remove(path))
		mustTest(t, os.Rename(path+"-original", path))
	}
	checkFile(t, root+"notes/report", "private")
}

func assertRestoreEmpty(t *testing.T, dir string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	mustTest(t, err)
	if len(files) != 0 {
		t.Fatalf("unexpected files in %s: %v", dir, files)
	}
}

func TestRestoreCopyRemoteLiteral(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Backup"))
	s, err := readState()
	mustTest(t, err)
	out := f.home + "/out"
	mustTest(t, os.Mkdir(out, 0700))
	root := f.home + "/first/" + versionArchive + "/" + firstID + "/" + restoreStamp
	mustTest(t, os.MkdirAll(root+"directory", 0700))
	testWrite(t, root+"directory/child", "child")
	testWrite(t, root+"name[1]*", "literal")
	testWrite(t, root+"name1test", "not it!")
	testWrite(t, root+"empty", "")
	mustTest(t, os.Symlink(root+"name1test", root+"link"))
	mustTest(t, os.Symlink(root+"directory", root+"alias"))
	// Exercise the explicit traversal flag even when the rclone executable
	// itself supplies a conflicting default after Drive's environment check.
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Rename(bin, bin+"-real"))
	mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
export RCLONE_NO_TRAVERSE=true
exec "$HOME/bin/rclone-real" "$@"
`), 0700))
	entries, err := listVersions(s, s.Jobs[0], "remote")
	mustTest(t, err)
	copyEntry := func(name string, size int64) error {
		entry := versionEntry{Path: restoreStamp + name}
		for _, listed := range entries {
			if listed.Path == entry.Path {
				entry = listed
				break
			}
		}
		entry.Size = size
		plan, err := planRestore(s, entry, out)
		mustTest(t, err)
		return restoreCopy(s, s.Jobs[0], "remote", entry, plan)
	}
	for name, size := range map[string]int64{"directory": 5, "missing": 0, "link": 7, "alias/child": 5, "name[1]*": 8} {
		if copyEntry(name, size) == nil {
			t.Errorf("accepted %q with expected size %d", name, size)
		}
	}
	assertRestoreEmpty(t, out)
	mustTest(t, copyEntry("name[1]*", 7))
	mustTest(t, copyEntry("empty", 0))
	for _, dir := range []string{out + "/", root} {
		checkFile(t, dir+"name[1]*", "literal")
		checkFile(t, dir+"empty", "")
	}
}

func TestRestoreCopyPublication(t *testing.T) {
	f := newDriveFixture(t)
	f.seed(f.job("Backup"))
	s, err := readState()
	mustTest(t, err)
	out := f.home + "/out"
	mustTest(t, os.Mkdir(out, 0700))
	// Supply a matching archive so the final destination guards are exercised.
	root := f.home + "/first/" + versionArchive + "/" + firstID + "/" + restoreStamp
	mustTest(t, os.MkdirAll(root, 0700))
	testWrite(t, root+"report", "data")
	entries, err := listVersions(s, s.Jobs[0], "remote")
	mustTest(t, err)
	entry := entries[0]
	plan, err := planRestore(s, entry, out)
	mustTest(t, err)
	bin := f.home + "/bin/rclone"
	mustTest(t, os.Rename(bin, bin+"-real"))
	for _, test := range []struct {
		script    string
		collision bool
	}{
		{`printf data; exit 1`, false},
		{`/bin/ln -sf "$HOME/rclone.conf" "$HOME"/out/.drive-restore-* && printf data`, false},
		{`printf keep > "$HOME/out/report"; printf data`, true},
		{`/bin/mv "$HOME/out" "$HOME/old" && /bin/mkdir "$HOME/out" && printf data`, false},
	} {
		mustTest(t, os.WriteFile(bin, []byte("#!/bin/sh\nif [ \"$1\" != cat ]; then exec \"$HOME/bin/rclone-real\" \"$@\"; fi\n"+test.script+"\n"), 0700))
		if restoreCopy(s, s.Jobs[0], "remote", entry, plan) == nil {
			t.Fatalf("published after %s", test.script)
		}
		if test.collision {
			checkFile(t, plan.Destination, "keep")
			mustTest(t, os.Remove(plan.Destination))
		}
		assertRestoreEmpty(t, out)
	}
	assertRestoreEmpty(t, f.home+"/old")
}
