package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMountLocationGuards(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root, err := cloudRoot()
	mustTest(t, err)
	a := Account{Name: "Sample Account", Type: "alias"}
	target := filepath.Join(root, a.Name)
	for _, name := range []string{"..", ".settings", "/root", "x/y", " trailing ", ""} {
		if mountNameOK(name) {
			t.Errorf("unsafe mount name %q", name)
		}
	}
	if err := checkMountDir(target, false); err != nil {
		t.Fatal(err)
	}
	checkMissing(t, root)
	mustTest(t, checkMountDir(target, true))
	info, err := os.Stat(target)
	mustTest(t, err)
	if info.Mode().Perm() != 0700 {
		t.Fatal(info.Mode())
	}
	testWrite(t, target+"/.hidden", "keep")
	if err := checkMountDir(target, true); err == nil {
		t.Fatal("accepted nonempty target")
	}
	checkFile(t, target+"/.hidden", "keep")
	mustTest(t, os.Rename(target, target+"-old"))
	mustTest(t, os.Symlink(target+"-old", target))
	if err := checkMountDir(target, false); err == nil {
		t.Fatal("accepted linked target")
	}
	mustTest(t, os.Rename(root, root+"-old"))
	mustTest(t, os.Symlink(root+"-old", root))
	if err := checkMountDir(root+"/elsewhere", true); err == nil {
		t.Fatal("followed linked parent")
	}
	checkMissing(t, root+"-old/elsewhere")
}

func TestMountStatusOwnershipAndMappings(t *testing.T) {
	root := t.TempDir() + "/Cloud"
	a := Account{Name: "demo", Type: "alias"}
	target := root + "/demo"
	s := &workerState{}
	owned := mountRecord{Path: target, Source: "test-token", Owned: true, ReadOnly: true}
	got := mountTarget(s, a, root, []mountRecord{owned})
	if got.Status != "mounted" || got.Token != owned.Source || got.Path != target {
		t.Fatal(got)
	}
	for _, records := range [][]mountRecord{{{Path: root}}, {{Path: target}}, {{Path: target + "/nested"}}, {owned, owned}, {owned, {Path: target}}} {
		if entry := mountTarget(s, a, root, records); entry.Status != "blocked" {
			t.Fatal(entry)
		}
	}
	for _, local := range []string{root, target, target + "/nested", root + "/DEMO"} {
		s.Jobs = []*mapping{{Local: local}}
		if entry := mountTarget(s, a, root, nil); entry.Status != "blocked" || entry.Problem != "This location overlaps a synced folder." {
			t.Fatal(entry)
		}
	}
}

func TestMountConfigAndSession(t *testing.T) {
	f := newDriveFixture(t)
	path, err := mountConfigPath()
	mustTest(t, err)
	checkJSON(t, path, f.home+"/rclone.conf")
	t.Setenv("RCLONE_CONFIG_FIRSTTEST_REMOTE", f.other)
	if _, err := mountConfigPath(); err == nil {
		t.Fatal("accepted ambiguous account override")
	}
	r := mountRecord{Path: f.home + "/Cloud/demo", Source: "session", Owned: true}
	if !uniqueMount([]mountRecord{r}, r.Path, r.Source) || uniqueMount([]mountRecord{r}, r.Path, "stale") || uniqueMount([]mountRecord{r, r}, r.Path, r.Source) {
		t.Fatal("mount session matching")
	}
}

func TestMountRequestsFailClosed(t *testing.T) {
	f := newDriveFixture(t)
	before := f.snapshot()
	raw := cliJSON(f.first)
	rows, err := listMounts()
	mustTest(t, err)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	checkMissing(t, f.home+"/Cloud")
	for _, args := range [][]string{{"mount", `{"name":"..","type":"alias"}`, ""}, {"mount", raw, "wrong"}, {"unmount", raw, ""}, {"open-mount", raw, "other"}, {"mount", raw}} {
		if _, err := request(args); err == nil {
			t.Fatalf("accepted invalid request %v", args)
		}
	}
	mustTest(t, withWorkerLock(func(s *workerState) error {
		if _, err := request([]string{"mount", raw, ""}); !errors.Is(err, errDriveBusy) {
			t.Fatal(err)
		}
		return nil
	}))
	checkJSON(t, f.snapshot(), before)
	checkMissing(t, f.home+"/Cloud")
	if err := serveMount([]string{"test", "alias", "invalid"}); err == nil {
		t.Fatal("invalid service invocation")
	}
}
