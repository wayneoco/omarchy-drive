package main

import (
	"errors"
	"net"
	"os"
	"syscall"
	"time"
)

var errRunEnded = errors.New("This transfer has ended or cannot be stopped. Reopen Drive and check Activity.")

// Linux abstract sockets disappear with the worker. Each attempt already has a
// unique random log ID; never expose a PID, reuse an endpoint or signal a group.
func stopAddress(log string) *net.UnixAddr {
	return &net.UnixAddr{Name: "@omarchy-drive-" + log, Net: "unixpacket"}
}

func sameUser(conn *net.UnixConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var same bool
	err = raw.Control(func(fd uintptr) {
		peer, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		same = err == nil && peer.Uid == uint32(os.Geteuid())
	})
	return err == nil && same
}

// This RPC must not acquire the transfer lock. Only the worker holding that
// lock can acknowledge a stop, and only for its own live rclone child.
func requestStop(log string) error {
	if !runLogName.MatchString(log) {
		return errRunEnded
	}
	s, err := readState()
	if err != nil {
		return err
	}
	if s.Active == "" || s.ActiveRun == nil || s.ActiveRun.Log != log {
		return errRunEnded
	}
	deadline := time.Now().Add(3 * time.Second)
	conn, err := net.DialTimeout("unixpacket", stopAddress(log).Name, 3*time.Second)
	if err != nil {
		return errRunEnded
	}
	defer conn.Close()
	if !sameUser(conn.(*net.UnixConn)) {
		return errRunEnded
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if _, err := conn.Write([]byte("stop")); err != nil {
		return errRunEnded
	}
	var reply [8]byte
	n, err := conn.Read(reply[:])
	if err != nil || string(reply[:n]) != "sent" {
		return errRunEnded
	}
	return nil
}

// Accept only one request per run. Bisync must finish writing its listings;
// even a single interrupt can make its next preview require --resync.
func listenForStop(listener *net.UnixListener, child *os.Process, twoWay bool) <-chan bool {
	done := make(chan bool, 1)
	go func() {
		defer close(done)
		defer listener.Close()
		for {
			conn, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			if !sameUser(conn) {
				conn.Close()
				continue
			}
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			var msg [8]byte
			n, err := conn.Read(msg[:])
			if err != nil || string(msg[:n]) != "stop" {
				conn.Close()
				continue
			}
			if twoWay || child.Signal(os.Interrupt) == nil {
				_, _ = conn.Write([]byte("sent"))
				done <- true
			}
			conn.Close()
			return
		}
	}()
	return done
}
