package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParseMountInfo(t *testing.T) {
	const source = "omarchy-drive-mount-1000-0123456789abcdef0123456789abcdef"
	const line = `41 25 0:32 / /Drive\040files\011x\012y\134040` + "\u00a0" + `z ro,nosuid,nodev shared:7 master:2 - fuse.rclone ` + source + ` rw,user_id=1000,group_id=1000`
	records, err := parseMountInfo(strings.NewReader(line+"\n"+`25 1 8:1 / / rw - ext4 /dev/data\040disk ro`), 1000)
	mustTest(t, err)
	want := mountRecord{MountID: "41", Path: "/Drive files\tx\ny\\040\u00a0z", Source: source, FSType: "fuse.rclone", ReadOnly: true, Owned: true, Device: "0:32", Root: "/"}
	if len(records) != 2 || records[0] != want || records[1] != (mountRecord{MountID: "25", Path: "/", Source: "/dev/data disk", FSType: "ext4", Device: "8:1", Root: "/"}) {
		t.Fatalf("unexpected mount information: %+v", records)
	}
	// Neither a read-only superblock nor a mount-level user_id is sufficient.
	for _, options := range []string{
		"rw - fuse.rclone " + source + " ro,user_id=1000",
		"ro,user_id=1000 - fuse.rclone " + source + " rw",
	} {
		got, err := parseMountInfo(strings.NewReader("41 25 0:32 / /Drive "+options), 1000)
		mustTest(t, err)
		if len(got) != 1 || got[0].Owned {
			t.Errorf("claimed mount with misplaced options: %s", options)
		}
	}
	for _, tc := range []struct{ old, replacement string }{
		{"0:32 / ", "0:32 /subdir "},
		{"fuse.rclone", "fuse.sshfs"},
		{"ro,nosuid", "rw,nosuid"},
		{"ro,nosuid", "noro,nosuid"},
		{"mount-1000-", "mount-1001-"},
		{"mount-1000-", "mount-01000-"},
		{source, "other-" + source},
		{source, source + "0"},
		{source, source[:len(source)-1]},
		{source, source[:len(source)-1] + "F"},
		{"user_id=1000", "user_id=10001"},
		{"user_id=1000", "nouser_id=1000"},
		{"user_id=1000,", ""},
	} {
		input := strings.Replace(line, tc.old, tc.replacement, 1)
		got, err := parseMountInfo(strings.NewReader(input), 1000)
		mustTest(t, err)
		if len(got) != 1 || got[0].Owned {
			t.Errorf("claimed foreign mount: %s", input)
		}
	}
}

func TestParseMountInfoWritable(t *testing.T) {
	const source = "omarchy-drive-write-1000-0123456789abcdef0123456789abcdef"
	const line = "41 25 0:32 / /Drive rw,nosuid - fuse.rclone " + source + " rw,user_id=1000,group_id=1000"
	records, err := parseMountInfo(strings.NewReader(line), 1000)
	mustTest(t, err)
	want := mountRecord{MountID: "41", Path: "/Drive", Source: source, FSType: "fuse.rclone", Owned: true, Device: "0:32", Root: "/"}
	if len(records) != 1 || records[0] != want {
		t.Fatalf("unexpected writable mount: %+v", records)
	}
	if err := checkMountOverlapIn("/Drive/new", records); err == nil {
		t.Fatal("allowed a transfer into a writable mount")
	}
	for _, tc := range []struct{ old, replacement string }{
		{"0:32 / ", "0:32 /subdir "},
		{"fuse.rclone", "fuse.sshfs"},
		{"rw,nosuid", "ro,nosuid"},
		{"rw,nosuid", "ro,rw,nosuid"},
		{"rw,nosuid", "nosuid"},
		{"rw,user_id", "ro,user_id"},
		{"rw,user_id", "ro,rw,user_id"},
		{"rw,user_id", "user_id"},
		{"write-1000-", "write-1001-"},
		{"write-1000-", "mount-1000-"},
		{source, source + "0"},
		{source, source[:len(source)-1] + "F"},
		{"user_id=1000", "user_id=1001"},
		{"user_id=1000,", ""},
	} {
		input := strings.Replace(line, tc.old, tc.replacement, 1)
		got, err := parseMountInfo(strings.NewReader(input), 1000)
		mustTest(t, err)
		if len(got) != 1 || got[0].Owned {
			t.Errorf("claimed foreign writable mount: %s", input)
		}
	}
}

func TestParseMountInfoDoesNotUsePartialResults(t *testing.T) {
	const valid = "25 1 8:1 / / rw - ext4 /dev/data rw\n"
	for _, tail := range []io.Reader{
		strings.NewReader("25 1 8:1 / / rw\n"),
		strings.NewReader("25 1 8:1 / / rw - ext4 /dev/data\n"),
		iotest.ErrReader(errors.New("read failed")),
	} {
		got, err := parseMountInfo(io.MultiReader(strings.NewReader(valid), tail), 1000)
		if err == nil || got != nil {
			t.Fatalf("partial mount table: %+v, %v", got, err)
		}
	}
}

func TestCheckMountOverlap(t *testing.T) {
	base := t.TempDir()
	parent := base + "/transfers"
	mount := parent + "/Drive"
	mustTest(t, os.MkdirAll(mount+"/dir", 0700))
	mustTest(t, os.Mkdir(parent+"/Drive2", 0700))
	mustTest(t, os.Symlink("transfers", base+"/alias"))
	mustTest(t, os.Symlink(mount+"/dir", base+"/inside"))
	mustTest(t, os.Symlink(mount+"/missing", base+"/dangling"))
	mustTest(t, os.Symlink("loop", base+"/loop"))
	records := []mountRecord{{Path: base, ReadOnly: true}, {Path: mount, ReadOnly: true, Owned: true}}
	for _, path := range []string{
		base, parent, mount, mount + "/", mount + "/dir", mount + "/new/file",
		base + "/alias", base + "/alias/Drive/new", base + "/inside",
		base + "/inside/../new", base + "/dangling/file", base + "/loop",
	} {
		if err := checkMountOverlapIn(path, records); err == nil {
			t.Errorf("allowed %q", path)
		}
	}
	for _, path := range []string{
		parent + "/Drive2", parent + "/Dri", base + "/other/new",
		base + "/alias/Drive2/file", base + "/alias/other",
	} {
		if err := checkMountOverlapIn(path, records); err != nil {
			t.Errorf("rejected %q: %v", path, err)
		}
	}
	mustTest(t, checkMountOverlapIn(mount, records[:1]))
}
