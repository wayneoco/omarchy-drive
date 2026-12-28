package main

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func uploadReview(t *testing.T, path, kind string) string {
	t.Helper()
	value, err := request([]string{"upload-source", path, kind})
	mustTest(t, err)
	return value.(string)
}

func TestUploadPrivateSources(t *testing.T) {
	f := newDriveFixture(t)
	markFirstRemotePending(t, f)
	private := f.base + "/write-cache"
	mustTest(t, os.MkdirAll(f.home+"/.config", 0700))
	mustTest(t, os.Symlink(private, f.home+"/cache-link"))
	mustTest(t, os.Symlink(f.home+"/rclone.conf", f.local+"/link"))
	mustTest(t, syscall.Mkfifo(f.local+"/pipe", 0600))
	before := f.snapshot()
	for _, path := range []string{f.home, f.home + "/.local", f.home + "/.config", f.home + "/rclone.conf", f.base, f.base + "/state.json", private, f.home + "/cache-link", f.local + "/link", f.local + "/pipe"} {
		for _, kind := range []string{"file", "folder"} {
			if _, err := reviewUpload(path, kind); err == nil {
				t.Fatalf("review allowed %s as %s", path, kind)
			}
		}
		info, err := os.Stat(path)
		mustTest(t, err)
		if worker("once", "Upload", path, "remote", cliJSON(f.second), uploadToken(path, info)) == nil {
			t.Fatal("worker accepted private source")
		}
	}
	checkJSON(t, f.snapshot(), before)
	files, err := os.ReadDir(f.other)
	mustTest(t, err)
	if len(files) != 0 {
		t.Fatal("private data copied to unrelated account")
	}
}

func TestUploadHardLinks(t *testing.T) {
	f := newDriveFixture(t)
	for _, source := range []string{f.home + "/rclone.conf", f.base + "/state.json"} {
		link := f.local + "/linked"
		mustTest(t, os.Link(source, link))
		for _, path := range []string{link, f.local} {
			info, err := os.Stat(path)
			mustTest(t, err)
			if err := worker("once", "Upload", path, "remote", cliJSON(f.second), uploadToken(path, info)); !errors.Is(err, errUploadPrivate) {
				t.Fatalf("hard link protection: %v", err)
			}
		}
		mustTest(t, os.Remove(link))
		checkMissing(t, f.other+"/linked")
	}
}

func TestUploadMountAliases(t *testing.T) {
	parent, err := openRestoreDir("/")
	mustTest(t, err)
	mustTest(t, parent.Close())
	mounts := []mountRecord{
		{Device: "8:1", Root: "/", Path: "/"},
		{Device: "0:23", Root: "/@home", Path: "/home"},
		{Device: "0:23", Root: "/@home/demo/.local/state/drive", Path: "/alias"},
		{Device: "0:23", Root: "/@home/demo", Path: "/external/home"},
		{Device: "8:2", Root: "/", Path: "/external/usb"},
		{Device: "0:42", Root: "/", Path: "/Cloud/fixture", Owned: true},
		{Device: "0:42", Root: "/docs", Path: "/mounted-docs"},
	}
	private := []string{"/home/demo/.local/state/drive"}
	for _, path := range []string{"/mounted-docs/file", "/alias", "/alias/cache/file", "/external/home", "/external/home/.local/state/drive/log", "/external"} {
		if checkUploadMounts(path, private, mounts) == nil {
			t.Fatalf("allowed alias or nested mount: %s", path)
		}
	}
	for _, path := range []string{"/home/demo/Documents", "/external/usb", "/alias-other"} {
		mustTest(t, checkUploadMounts(path, private, mounts))
	}
}

func TestUploadResolvedConfiguration(t *testing.T) {
	f := newDriveFixture(t)
	config := f.local + "/settings"
	mustTest(t, os.Rename(f.home+"/rclone.conf", config))
	mustTest(t, os.Symlink(config, f.home+"/rclone.conf"))
	if _, err := reviewUpload(f.local, "folder"); err == nil {
		t.Fatal("allowed parent of resolved config")
	}
	if _, err := reviewUpload(config, "file"); err == nil {
		t.Fatal("allowed resolved config")
	}
}

func TestUploadRejectsReplacement(t *testing.T) {
	for _, kind := range []string{"file", "folder"} {
		t.Run(kind, func(t *testing.T) {
			f := newDriveFixture(t)
			path := f.local
			if kind == "file" {
				path += "/report"
				testWrite(t, path, "reviewed")
			}
			token := uploadReview(t, path, kind)
			before := f.snapshot()
			mustTest(t, os.Rename(path, path+"-old"))
			if kind == "file" {
				testWrite(t, path, "replaced")
			} else {
				mustTest(t, os.Mkdir(path, 0700))
				testWrite(t, path+"/report", "replaced")
			}
			if !errors.Is(worker("once", "Upload", path, "remote", cliJSON(f.first), token), errUploadChanged) {
				t.Fatal("allowed replaced source")
			}
			if worker("once", "Upload", path, "remote", cliJSON(f.first)) == nil {
				t.Fatal("accepted unreviewed upload")
			}
			checkJSON(t, f.snapshot(), before)
			checkMissing(t, f.remote+"/report")
		})
	}
}

func TestUploadPinsSelectedSource(t *testing.T) {
	for _, kind := range []string{"file", "folder"} {
		t.Run(kind, func(t *testing.T) {
			f := newDriveFixture(t)
			name := "/report [1].txt"
			testWrite(t, f.local+name, "original")
			mustTest(t, os.Symlink(f.home+"/rclone.conf", f.local+"/secret"))
			path := f.local
			if kind == "file" {
				path += name
			}
			bin := f.home + "/bin/rclone"
			mustTest(t, os.Rename(bin, bin+"-real"))
			mustTest(t, os.WriteFile(bin, []byte(`#!/bin/sh
set -e
if [ "$1" = copy ] || [ "$1" = copyto ]; then
  /bin/mv "$HOME/local" "$HOME/old"
  /bin/mkdir "$HOME/local"
  printf replaced > "$HOME/local/report [1].txt"
fi
exec rclone-real "$@"
`), 0700))
			f.do("once", "Upload", path, "remote", cliJSON(f.first), uploadReview(t, path, kind))
			f.checkLatest("Upload", "")
			checkFile(t, f.remote+name, "original")
			checkMissing(t, f.remote+"/secret")
			mustTest(t, os.Rename(bin+"-real", bin))
			f.do("once", "Upload", path, "remote", cliJSON(f.first), uploadReview(t, path, kind))
			checkFile(t, f.remote+name, "original")
		})
	}
}
