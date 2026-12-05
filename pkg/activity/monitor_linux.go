//go:build linux

package activity

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// evdevMonitor watches all selected input nodes through one epoll goroutine.
// It works on Wayland without compositor-specific IPC and requires read access
// to /dev/input.
type evdevMonitor struct {
	lastInput   atomic.Int64
	deviceCount atomic.Int64
	files       map[int]*os.File
	paths       func() []string
	done        chan struct{}
	stopped     chan struct{}
	events      chan struct{}
	epollFD     int
	once        sync.Once
}

func newMonitor(_ time.Duration) Monitor {
	m, err := newEvdevMonitor(inputEventPaths)
	if err != nil {
		return activeMonitor{}
	}
	return m
}

func newEvdevMonitor(paths func() []string) (*evdevMonitor, error) {
	epollFD, err := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
	if err != nil {
		return nil, err
	}
	m := &evdevMonitor{
		done:    make(chan struct{}),
		stopped: make(chan struct{}),
		events:  make(chan struct{}, 1),
		epollFD: epollFD,
		files:   make(map[int]*os.File),
		paths:   paths,
	}
	m.lastInput.Store(time.Now().UnixNano())
	m.syncDevices()
	go m.watch()
	return m, nil
}

// syncDevices runs only on the watcher goroutine after initial setup. Rescanning
// also handles receivers that disappear during sleep and return at a new node.
func (m *evdevMonitor) syncDevices() {
	paths := make(map[string]bool)
	for _, path := range m.paths() {
		paths[path] = true
	}
	for fd, file := range m.files {
		current, err := os.Stat(file.Name())
		opened, statErr := file.Stat()
		if !paths[file.Name()] || err != nil || statErr != nil || !os.SameFile(current, opened) {
			m.removeDevice(fd)
			continue
		}
		delete(paths, file.Name())
	}
	for path := range paths {
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			continue
		}
		file := os.NewFile(uintptr(fd), path)
		if err := unix.EpollCtl(m.epollFD, unix.EPOLL_CTL_ADD, fd, &unix.EpollEvent{
			Events: unix.EPOLLIN,
			Fd:     int32(fd),
		}); err != nil {
			_ = file.Close()
			continue
		}
		m.files[fd] = file
	}
	m.deviceCount.Store(int64(len(m.files)))
}

func (m *evdevMonitor) removeDevice(fd int) {
	if file, ok := m.files[fd]; ok {
		// EPOLLHUP/EPOLLERR are level-triggered: leaving a disconnected input
		// node registered makes epoll and read spin forever (usually ENODEV).
		_ = unix.EpollCtl(m.epollFD, unix.EPOLL_CTL_DEL, fd, nil)
		_ = file.Close()
		delete(m.files, fd)
		m.deviceCount.Store(int64(len(m.files)))
	}
}

func inputEventPaths() []string {
	patterns := []string{
		"/dev/input/by-id/*-event-kbd",
		"/dev/input/by-id/*-event-mouse",
	}
	seen := make(map[string]bool)
	paths := make([]string, 0)
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		for _, path := range matches {
			realPath, err := filepath.EvalSymlinks(path)
			if err != nil || seen[realPath] {
				continue
			}
			seen[realPath] = true
			paths = append(paths, realPath)
		}
	}
	return paths
}

func (m *evdevMonitor) watch() {
	defer close(m.stopped)
	defer func() {
		for fd := range m.files {
			m.removeDevice(fd)
		}
		_ = unix.Close(m.epollFD)
	}()
	epollEvents := make([]unix.EpollEvent, 16)
	timevalSize := int(unsafe.Sizeof(unix.Timeval{}))
	eventSize := timevalSize + 8
	buffer := make([]byte, eventSize*32)
	nextScan := time.Now().Add(time.Second)
	for {
		count, err := unix.EpollWait(m.epollFD, epollEvents, 1000)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		for i := 0; i < count; i++ {
			fd := int(epollEvents[i].Fd)
			if epollEvents[i].Events&(unix.EPOLLHUP|unix.EPOLLERR) != 0 {
				m.removeDevice(fd)
				continue
			}
			n, readErr := unix.Read(fd, buffer)
			if readErr == unix.EAGAIN || readErr == unix.EINTR {
				continue
			}
			if readErr != nil || n == 0 {
				m.removeDevice(fd)
				continue
			}
			meaningful := false
			for offset := 0; offset+eventSize <= n; offset += eventSize {
				eventType := uint16(buffer[offset+timevalSize]) |
					uint16(buffer[offset+timevalSize+1])<<8
				if eventType == unix.EV_KEY || eventType == unix.EV_REL || eventType == unix.EV_ABS {
					meaningful = true
					break
				}
			}
			if meaningful {
				m.lastInput.Store(time.Now().UnixNano())
				select {
				case m.events <- struct{}{}:
				default:
				}
			}
		}
		select {
		case <-m.done:
			return
		default:
		}
		if !time.Now().Before(nextScan) {
			m.syncDevices()
			nextScan = time.Now().Add(time.Second)
		}
	}
}

func (m *evdevMonitor) Idle() bool {
	// Without readable input devices, keep the dashboard active. Continue
	// rescanning so permissions changes and newly connected devices recover.
	return m.deviceCount.Load() > 0 && time.Since(time.Unix(0, m.lastInput.Load())) >= time.Second
}

func (m *evdevMonitor) Events() <-chan struct{} { return m.events }

func (m *evdevMonitor) Close() {
	m.once.Do(func() {
		close(m.done)
	})
	<-m.stopped
}

type activeMonitor struct{}

func (activeMonitor) Idle() bool              { return false }
func (activeMonitor) Events() <-chan struct{} { return nil }
func (activeMonitor) Close()                  {}
