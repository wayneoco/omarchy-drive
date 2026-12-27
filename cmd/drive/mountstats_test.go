package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
)

const idleCacheReply = `{"diskCache":{"bytesUsed":4294967296,"uploadsQueued":0,"uploadsInProgress":0,"erroredFiles":0,"outOfSpace":false,"files":2},"inUse":1}`

func mockWritableRC(t *testing.T, handler http.HandlerFunc) writableRC {
	t.Helper()
	path := t.TempDir() + "/rc"
	listener, err := net.Listen("unix", path)
	mustTest(t, err)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.IsAbs() || r.Header.Get("Content-Type") != "application/json" || err != nil || string(body) != "{}" {
			t.Error("expected a direct JSON POST with empty parameters")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		handler(w, r)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return writableRC(path)
}

func cacheReplies(t *testing.T, stats, queue string) writableRC {
	t.Helper()
	return mockWritableRC(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/vfs/stats":
			io.WriteString(w, stats)
		case "/vfs/queue":
			io.WriteString(w, queue)
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func TestWritableSocket(t *testing.T) {
	want := fmt.Sprintf("/run/user/%d/omarchy-drive/test.sock", os.Geteuid())
	if got := writableSocket("test"); got != want {
		t.Fatal(got)
	}
	if writableSocket("../outside") != "" || checkWritableIdle("") == nil {
		t.Fatal("accepted unsafe socket token")
	}
	if _, err := writableStats("../outside"); err == nil {
		t.Fatal("accepted unsafe stats token")
	}
}

func TestWritableStats(t *testing.T) {
	for _, tc := range []struct {
		queued, uploading int
	}{{0, 0}, {3, 0}, {0, 2}, {3, 2}} {
		reply := strings.Replace(idleCacheReply, `"uploadsQueued":0`, fmt.Sprintf(`"uploadsQueued":%d`, tc.queued), 1)
		reply = strings.Replace(reply, `"uploadsInProgress":0`, fmt.Sprintf(`"uploadsInProgress":%d`, tc.uploading), 1)
		socket := cacheReplies(t, reply, `{"queue":[]}`)
		stats, err := socket.stats()
		mustTest(t, err)
		if stats != (cacheStats{Pending: tc.queued, Uploading: tc.uploading, CacheBytes: 1 << 32}) {
			t.Fatal(stats)
		}
		if err := socket.checkIdle(); (err == nil) != (tc.queued == 0 && tc.uploading == 0) {
			t.Fatalf("idle check for %+v: %v", stats, err)
		}
	}
}

func TestWritableStatsFailClosed(t *testing.T) {
	bad := []string{
		`{}`, `{"diskCache":null}`, `{"diskCache":{}}`, `not JSON`, idleCacheReply + `{}`,
		idleCacheReply + strings.Repeat(" ", 1<<16),
		strings.Replace(idleCacheReply, `"inUse":1`, `"error":"failed"`, 1),
		strings.Replace(idleCacheReply, `"erroredFiles":0`, `"erroredFiles":1`, 1),
	}
	for _, field := range []string{`"uploadsQueued":0`, `"uploadsInProgress":0`, `"bytesUsed":4294967296`, `"erroredFiles":0`, `"outOfSpace":false`} {
		name, _, _ := strings.Cut(field, ":")
		for _, value := range []string{"null", "-1", "true", `"0"`} {
			bad = append(bad, strings.Replace(idleCacheReply, field, name+":"+value, 1))
		}
		bad = append(bad, strings.Replace(idleCacheReply, field+",", "", 1))
	}
	for i, reply := range bad {
		if _, err := cacheReplies(t, reply, `{"queue":[]}`).stats(); err == nil {
			t.Errorf("accepted bad stats case %d: %.180s", i, reply)
		}
	}
}

func TestWritableIdleRequiresEmptyQueue(t *testing.T) {
	for _, queue := range []string{
		``, `{}`, `null`, `[]`, `{"queue":null}`, `{"queue":{}}`, `{"queue":[{"name":"pending"}]}`,
		`{"queue":[]} garbage`, `{"queue":[],"error":"failed"}`,
	} {
		if err := cacheReplies(t, idleCacheReply, queue).checkIdle(); err == nil {
			t.Errorf("accepted queue %q", queue)
		}
	}
}

func TestWritableRCFailures(t *testing.T) {
	if err := writableRC(t.TempDir() + "/missing").checkIdle(); err == nil {
		t.Fatal("accepted missing socket")
	}
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusInternalServerError} {
		socket := mockWritableRC(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/vfs/stats" {
				t.Error("followed redirect")
				return
			}
			w.Header().Set("Location", "/redirect")
			w.WriteHeader(status)
			io.WriteString(w, idleCacheReply)
		})
		if _, err := socket.stats(); err == nil {
			t.Errorf("accepted HTTP %d", status)
		}
	}
	socket := mockWritableRC(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	if _, err := socket.stats(); err == nil {
		t.Fatal("accepted stalled server")
	}
}
