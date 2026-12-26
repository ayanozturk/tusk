package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
)

type inotifyWatch struct {
	fd   int
	dirs map[int]string
}

func newWatch() directoryWatch { return &inotifyWatch{fd: -1} }

func (w *inotifyWatch) close() {
	if w.fd >= 0 {
		syscall.Close(w.fd)
		w.fd = -1
	}
}

func (w *inotifyWatch) reset() bool {
	w.close()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		return false
	}
	w.dirs = make(map[int]string)
	w.fd = fd
	return true
}

func (w *inotifyWatch) add(root *os.Root, path string) bool {
	dir, err := root.Open(path)
	if err != nil {
		return false
	}
	defer dir.Close()
	// Watch the opened directory, keeping resolution anchored to os.Root.
	const mask = syscall.IN_ONLYDIR | syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_MOVE | syscall.IN_MODIFY | syscall.IN_ATTRIB | syscall.IN_CLOSE_WRITE | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF
	wd, err := syscall.InotifyAddWatch(w.fd, "/proc/self/fd/"+strconv.FormatUint(uint64(dir.Fd()), 10), mask)
	if err != nil {
		return false
	}
	if _, exists := w.dirs[wd]; exists {
		return false
	}
	w.dirs[wd] = path
	return true
}

const invalidWatchMask = syscall.IN_ISDIR | syscall.IN_IGNORED | syscall.IN_Q_OVERFLOW | syscall.IN_UNMOUNT | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF

func (w *inotifyWatch) parseEventBatch(b []byte, paths map[string]bool) (map[string]bool, bool) {
	for len(b) > 0 {
		if len(b) < syscall.SizeofInotifyEvent {
			return nil, false
		}
		wd := int(binary.NativeEndian.Uint32(b))
		mask := binary.NativeEndian.Uint32(b[4:])
		size := int(binary.NativeEndian.Uint32(b[12:]))
		b = b[syscall.SizeofInotifyEvent:]
		dir, known := w.dirs[wd]
		if !known || size <= 0 || size > len(b) || mask&invalidWatchMask != 0 {
			return nil, false
		}
		name := string(bytes.TrimRight(b[:size], "\x00"))
		b = b[size:]
		if strings.EqualFold(path.Ext(name), ".php") {
			if paths == nil {
				paths = make(map[string]bool)
			}
			paths[path.Join(dir, name)] = true
		}
	}
	return paths, true
}

// Coalesce events by path. A rename contributes both endpoints. Directory
// changes invalidate the descriptor mapping, so rebuild all watches then.
func (w *inotifyWatch) changes() (map[string]bool, bool) {
	var buf [16384]byte
	var paths map[string]bool
	// Bound work during a sustained stream of writes.
	for batch := 0; batch < 16; batch++ {
		n, err := syscall.Read(w.fd, buf[:])
		if err == syscall.EAGAIN {
			return paths, true
		}
		if err != nil || n <= 0 {
			return nil, false
		}
		var ok bool
		paths, ok = w.parseEventBatch(buf[:n], paths)
		if !ok {
			return nil, false
		}
	}
	return nil, false
}
