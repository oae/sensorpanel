//go:build linux

package activity

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Pipes exercise real level-triggered epoll readiness and hangup without
// requiring /dev/input permissions or disconnecting the user's devices.
func TestEvdevMonitorDisconnectAndReconnect(t *testing.T) {
	reader, writer, path := activityPipe(t)
	var mu sync.Mutex
	paths := []string{path}
	m, err := newEvdevMonitor(func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.deviceCount.Load() != 1 {
		t.Fatal("initial device was not registered")
	}
	writeActivity(t, writer)
	waitActivity(t, m)

	mu.Lock()
	paths = nil
	mu.Unlock()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return m.deviceCount.Load() == 0 })
	// Without unregistering the hung-up descriptor, this used to generate
	// millions of failed reads a second and consume an entire CPU core.
	var events [1]unix.EpollEvent
	n, err := unix.EpollWait(m.epollFD, events[:], 0)
	if err != nil || n != 0 {
		t.Fatalf("disconnected device remains in epoll: events=%d, err=%v", n, err)
	}
	m.lastInput.Store(time.Now().Add(-time.Minute).UnixNano())
	if m.Idle() {
		t.Fatal("monitor without devices must fall back to active")
	}
	_ = reader.Close()

	_, replacement, replacementPath := activityPipe(t)
	mu.Lock()
	paths = []string{replacementPath}
	mu.Unlock()
	waitFor(t, func() bool { return m.deviceCount.Load() == 1 })
	writeActivity(t, replacement)
	waitActivity(t, m)
	if m.Idle() {
		t.Fatal("input from a reconnected device did not restore activity")
	}
	m.Close()
	m.Close() // Shutdown is safe to call repeatedly.
}

func TestEvdevMonitorFindsDevicesAfterStartingWithoutAny(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	m, err := newEvdevMonitor(func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.Idle() {
		t.Fatal("monitor without devices must report active")
	}
	_, writer, path := activityPipe(t)
	mu.Lock()
	paths = []string{path}
	mu.Unlock()
	waitFor(t, func() bool { return m.deviceCount.Load() == 1 })
	writeActivity(t, writer)
	waitActivity(t, m)
}

func TestEvdevMonitorHandlesReusedDevicePath(t *testing.T) {
	_, oldWriter, oldPath := activityPipe(t)
	path := filepath.Join(t.TempDir(), "event0")
	if err := os.Symlink(oldPath, path); err != nil {
		t.Fatal(err)
	}
	m, err := newEvdevMonitor(func() []string { return []string{path} })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	writeActivity(t, oldWriter)
	waitActivity(t, m)

	// Keep the old pipe alive: only comparing the pathname would miss this
	// replacement, just as a reused /dev/input/eventN can hide a new device.
	_, newWriter, newPath := activityPipe(t)
	replacement := filepath.Join(filepath.Dir(path), "replacement")
	if err := os.Symlink(newPath, replacement); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	writeActivity(t, newWriter)
	waitActivity(t, m)
	if m.deviceCount.Load() != 1 {
		t.Fatal("replaced input device was not registered")
	}
}

func activityPipe(t *testing.T) (*os.File, *os.File, string) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})
	return reader, writer, fmt.Sprintf("/proc/self/fd/%d", reader.Fd())
}

func writeActivity(t *testing.T, writer *os.File) {
	t.Helper()
	timevalSize := int(unsafe.Sizeof(unix.Timeval{}))
	event := make([]byte, timevalSize+8)
	binary.NativeEndian.PutUint16(event[timevalSize:], unix.EV_REL)
	if _, err := writer.Write(event); err != nil {
		t.Fatal(err)
	}
}

func waitActivity(t *testing.T, m *evdevMonitor) {
	t.Helper()
	select {
	case <-m.Events():
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for input activity")
	}
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for device rescan")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
