package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorReadOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir, err := workerDir()
	if err != nil {
		t.Fatal(err)
	}
	if d := diagnose(); d.State != "missing" || !d.Preferences {
		t.Fatalf("unexpected fresh state: %+v", d)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("diagnostics created a state directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ raw, state string }{
		{`{"jobs":[],"history":[]}`, "ok"},
		{`{"jobs":[],"active":"sensitive"}`, "interrupted"},
		{`{"jobs":[{"private":"sensitive"}]}`, "invalid"},
	} {
		path := filepath.Join(dir, "state.json")
		if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		val, err := request([]string{"doctor"})
		if err != nil || val.(diagnostic).State != tc.state {
			t.Fatalf("want %s: %v %v", tc.state, val, err)
		}
		out, err := json.Marshal(val)
		if err != nil || strings.Contains(string(out), "sensitive") || strings.Contains(string(out), home) {
			t.Fatal("invalid or private diagnostic output")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != tc.raw {
			t.Fatal("state changed")
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Fatal("unexpected diagnostic side effect")
		}
	}
}

func TestDoctorMountHealth(t *testing.T) {
	token := writePrefix() + strings.Repeat("a", 32)
	cache := map[string]writeSession{"remote": {Token: token}}
	live := mountRecord{Path: "/mount", Source: token, Owned: true}
	for _, tc := range []struct {
		records []mountRecord
		cache   map[string]writeSession
		want    string
	}{
		{nil, nil, "idle"},
		{nil, cache, "recovery"},
		{[]mountRecord{live}, cache, "mounted"},
		{[]mountRecord{live}, nil, "unknown"},
		{[]mountRecord{live, live}, cache, "unknown"},
		{[]mountRecord{{Path: "/ro", Owned: true, ReadOnly: true}}, cache, "recovery"},
	} {
		if got := mountHealth(tc.records, tc.cache); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}
