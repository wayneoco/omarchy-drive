package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func FuzzRemotePath(f *testing.F) {
	for _, name := range []string{"", "/", "../x", "a/./b", "foo//bar", "a\x00b", "Straße/資料", "file[1]*"} {
		f.Add(name)
	}
	f.Fuzz(func(t *testing.T, name string) {
		if !validRemotePath(name) {
			return
		}
		if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." || strings.ContainsRune(name, 0) {
			t.Fatal("accepted a non-canonical relative path")
		}
		child := name + "/child"
		if !remoteOverlap(name, child) || !remoteOverlap(child, name) {
			t.Fatal("missed parent/child overlap")
		}
	})
}

func FuzzMappingRoundTrip(f *testing.F) {
	f.Add([]byte(`{"id":"demo","local":"/tmp/example","remote":"example","identity":[1,2],"mode":"Backup","minutes":15,"last":0,"paused":false,"ready":true}`))
	f.Add([]byte(`{"id":null}`))
	f.Add([]byte(`{`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		job, err := decodeMapping(raw, true)
		if err != nil {
			return
		}
		// Saving a legacy mapping must produce a readable, explicitly bound mapping.
		saved, err := json.Marshal(job)
		if err != nil {
			t.Fatal(err)
		}
		again, err := decodeMapping(saved, false)
		if err != nil || !reflect.DeepEqual(job, again) {
			t.Fatalf("mapping changed on save: %v", err)
		}
	})
}
