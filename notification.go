package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	notificationColumns = 21
	notificationRows    = 4
	messageBytes        = 84
	queueSize           = 32
	socketName          = "notify.sock"
)

type notification struct {
	lines []string
	scale int
}

func wrapNotification(text string, columns int) (lines []string) {
	for len(text) > columns {
		end := columns
		if i := strings.LastIndexByte(text[:end+1], ' '); i > 0 {
			end = i
		}
		lines = append(lines, text[:end])
		text = strings.TrimLeft(text[end:], " ")
	}
	return append(lines, text)
}

// Render ASCII without leaking control sequences or silently clipping a message.
func parseNotification(raw string) (notification, error) {
	if len(raw) > messageBytes {
		return notification{}, fmt.Errorf("message exceeds %d bytes", messageBytes)
	}
	for _, b := range []byte(raw) {
		if b < ' ' || b > '~' {
			return notification{}, errors.New("use printable ASCII")
		}
	}
	text := strings.ToUpper(strings.Join(strings.Fields(raw), " "))
	if text == "" {
		return notification{}, errors.New("empty message")
	}
	lines := wrapNotification(text, notificationColumns)
	if len(lines) > notificationRows {
		return notification{}, errors.New("message does not fit four lines")
	}
	for _, layout := range []struct{ scale, columns, rows int }{{3, 7, 2}, {2, 10, 3}} {
		if large := wrapNotification(text, layout.columns); len(large) <= layout.rows {
			return notification{large, layout.scale}, nil
		}
	}
	return notification{lines, 1}, nil
}

func serveNotification(conn net.Conn, inbox chan<- notification) {
	defer conn.Close()
	// A slow sender cannot delay the panel. It can occupy this accept loop
	// for at most one second, and the message buffer has a fixed bound.
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	reader := bufio.NewReaderSize(conn, messageBytes+1)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		_, _ = fmt.Fprintln(conn, "ERR send one short newline-terminated message")
		return
	}
	msg, err := parseNotification(string(line[:len(line)-1]))
	if err != nil {
		_, _ = fmt.Fprintln(conn, "ERR "+err.Error())
		return
	}
	select {
	case inbox <- msg:
		_, _ = fmt.Fprintln(conn, "OK")
	default:
		_, _ = fmt.Fprintln(conn, "ERR queue full")
	}
}

func listenNotifications(dir string) (<-chan notification, func(), error) {
	// The bind-mounted host directory is per-user and already mode 0700.
	// Keep a lock for the lifetime of the socket so two launches cannot
	// replace each other's endpoints. Refuse non-sockets at a stale path.
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, nil, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode().Perm() != 0700 || !ok || owner.Uid != uint32(os.Geteuid()) {
		return nil, nil, errors.New("notification directory must be owned by the dashboard user and mode 0700")
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".listener.lock"), os.O_CREATE|syscall.O_NOFOLLOW|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (<-chan notification, func(), error) {
		lock.Close()
		return nil, nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fail(fmt.Errorf("notification endpoint already owned: %w", err))
	}
	path := filepath.Join(dir, socketName)
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fail(errors.New("notification endpoint is not a socket"))
		}
		if err := os.Remove(path); err != nil {
			return fail(err)
		}
	} else if !os.IsNotExist(err) {
		return fail(err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return fail(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		listener.Close()
		return fail(err)
	}
	inbox := make(chan notification, queueSize)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			serveNotification(conn, inbox)
		}
	}()
	return inbox, func() { listener.Close(); <-done; lock.Close() }, nil
}

func loadNotificationDuration(dir string) int {
	if dir == "" {
		return defaultNotificationSeconds
	}
	f, err := os.OpenFile(filepath.Join(dir, "duration"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return defaultNotificationSeconds
	}
	defer f.Close()
	var data [16]byte
	n, _ := f.Read(data[:])
	v, err := strconv.Atoi(strings.TrimSpace(string(data[:n])))
	if err != nil || v < minNotificationSeconds || v > maxNotificationSeconds {
		return defaultNotificationSeconds
	}
	return v
}

func saveNotificationDuration(dir string, duration int) error {
	if dir == "" {
		return nil
	}
	f, err := os.CreateTemp(dir, ".duration-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := fmt.Fprintln(f, duration)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "duration"))
}
