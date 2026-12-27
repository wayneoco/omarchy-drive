package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type cacheStats struct {
	Pending, Uploading int
	CacheBytes         int64
}

func writableSocket(token string) string {
	if !safeComponent(token) {
		return ""
	}
	return fmt.Sprintf("/run/user/%d/omarchy-drive/%s.sock", os.Geteuid(), token)
}

func writableStats(token string) (cacheStats, error) {
	return writableRC(writableSocket(token)).stats()
}

func checkWritableIdle(token string) error {
	return writableRC(writableSocket(token)).checkIdle()
}

type writableRC string

var errCacheUnknown = errors.New("Cannot verify the mount's upload status. Keep it mounted and try again.")
var errUploadsPending = errors.New("Wait for pending uploads to finish before unmounting.")

func (socket writableRC) post(endpoint string, result any) error {
	client := http.Client{
		Timeout: time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				conn, err := (&net.Dialer{}).DialContext(ctx, "unix", string(socket))
				if err != nil {
					return nil, err
				}
				if !sameUser(conn.(*net.UnixConn)) {
					conn.Close()
					return nil, errCacheUnknown
				}
				return conn, nil
			},
		},
	}
	resp, err := client.Post("http://localhost/vfs/"+endpoint, "application/json", strings.NewReader("{}"))
	if err != nil {
		return errCacheUnknown
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errCacheUnknown
	}
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit || json.Unmarshal(body, result) != nil {
		return errCacheUnknown
	}
	return nil
}

func (socket writableRC) stats() (cacheStats, error) {
	// Missing or null counters must not look like an idle cache.
	var reply struct {
		Error     json.RawMessage `json:"error"`
		DiskCache struct {
			Queued     *int   `json:"uploadsQueued"`
			InProgress *int   `json:"uploadsInProgress"`
			BytesUsed  *int64 `json:"bytesUsed"`
			Errored    *int   `json:"erroredFiles"`
			OutOfSpace *bool  `json:"outOfSpace"`
		} `json:"diskCache"`
	}
	if err := socket.post("stats", &reply); err != nil {
		return cacheStats{}, err
	}
	disk := reply.DiskCache
	if reply.Error != nil || disk.Queued == nil || *disk.Queued < 0 || disk.InProgress == nil || *disk.InProgress < 0 ||
		disk.BytesUsed == nil || *disk.BytesUsed < 0 || disk.Errored == nil || *disk.Errored < 0 || disk.OutOfSpace == nil {
		return cacheStats{}, errCacheUnknown
	}
	if *disk.OutOfSpace || *disk.Errored != 0 {
		return cacheStats{}, errors.New("The mount cache is out of space or has file errors. Keep it mounted and check the cache.")
	}
	return cacheStats{Pending: *disk.Queued, Uploading: *disk.InProgress, CacheBytes: *disk.BytesUsed}, nil
}

func (socket writableRC) checkIdle() error {
	stats, err := socket.stats()
	if err != nil {
		return err
	}
	if stats.Pending != 0 || stats.Uploading != 0 {
		return errUploadsPending
	}
	var reply struct {
		Error json.RawMessage   `json:"error"`
		Queue []json.RawMessage `json:"queue"`
	}
	if err := socket.post("queue", &reply); err != nil {
		return err
	}
	if reply.Error != nil || reply.Queue == nil {
		return errCacheUnknown
	}
	if len(reply.Queue) != 0 {
		return errUploadsPending
	}
	return nil
}
