package main

import (
	"strings"
	"testing"
)

func TestMirrorRejectsInheritedDeletionAfterPreview(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Mirror")
	job["minutes"], job["exclude"] = 0, []string{"*.tmp"}
	testWrite(t, f.local+"/included", "content")
	testWrite(t, f.remote+"/keep.tmp", "excluded")
	raw := cliJSON(job)
	_, err := preview("add", raw)
	mustTest(t, err)
	before := f.snapshot()
	t.Setenv("RCLONE_DELETE_EXCLUDED", "true")
	if err := worker("add", raw); err == nil || !strings.Contains(err.Error(), "unsupported RCLONE_") {
		t.Fatalf("expected override rejection after preview, got %v", err)
	}
	checkFile(t, f.remote+"/keep.tmp", "excluded")
	checkMissing(t, f.remote+"/included")
	checkJSON(t, f.snapshot(), before)
}

func TestRcloneEnvironmentGuard(t *testing.T) {
	f := newDriveFixture(t)
	for _, key := range []string{"RCLONE_COPY_LINKS", "RCLONE_DRY_RUN", "RCLONE_CONFIG_PRIVATE_TOKEN", "RCLONE_FILTER", "RCLONE_NO_TRAVERSE"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "private-value")
			_, err := configured()
			if err == nil || !strings.Contains(err.Error(), "unsupported RCLONE_") || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "private-value") {
				t.Fatal("expected a fixed, private error before listing remotes")
			}
			if _, err := preview("add", cliJSON(f.job("Backup"))); err == nil {
				t.Fatal("unsafe preview allowed")
			}
		})
	}
	t.Setenv("RCLONE_BWLIMIT", "1M")
	t.Setenv("RCLONE_CONFIG_PASS", "fixture")
	t.Setenv("RCLONE_PASSWORD_COMMAND", "fixture")
	mustTest(t, checkRcloneEnv())
}

func TestModeChangeRejectsOverrideBeforeSaving(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Two-way")
	job["ready"], job["baseline"] = true, secondID
	f.seed(job)
	testWrite(t, f.remote+"/extra", "untouched")
	testWrite(t, f.local+"/keep", "source")
	edit := cliJSON([]any{f.onlyJob(), "Mirror", 0})
	_, err := preview("settings", edit)
	mustTest(t, err)
	before := f.snapshot()
	t.Setenv("RCLONE_COPY_LINKS", "true")
	if err := worker("settings", edit); err == nil || !strings.Contains(err.Error(), "unsupported RCLONE_") {
		t.Fatalf("mode change did not reject override: %v", err)
	}
	checkJSON(t, f.snapshot(), before)
	checkMissing(t, f.home+"/systemctl.log")
	checkFile(t, f.remote+"/extra", "untouched")
	checkMissing(t, f.remote+"/keep")
}

func TestScheduledOverridePausesWithoutTransfer(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["ready"] = true
	f.seed(job)
	testWrite(t, f.local+"/new", "data")
	t.Setenv("RCLONE_DRY_RUN", "true")
	f.do("due")
	checkJSON(t, f.onlyJob()["paused"], true)
	checkJSON(t, f.onlyJob()["failed"], true)
	checkMissing(t, f.remote+"/new")
	if _, err := request([]string{"versions", firstID, "remote"}); err == nil {
		t.Fatal("remote archive operation allowed with unsupported environment")
	}
	versionRPC(t, "versions", firstID, "local")
}
