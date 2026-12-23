package logging

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"
)

// The files of a service's log: the one written to, and 31 before it, of 2 MB each at most.
const (
	largestFile = 2_097_152
	filesKept   = 31
)

// file is a log that starts a new file when a line would take it past its size, as Python's RotatingFileHandler does:
// trader.log becomes trader.log.1, which was trader.log.2, and so on, the last one going.
type file struct {
	mutex   sync.Mutex
	path    string
	largest int64
	kept    int
	open    *os.File
	size    int64
}

func openFile(path string, largest int64, kept int) (*file, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f := &file{path: path, largest: largest, kept: kept}
	return f, f.reopen()
}

func (f *file) reopen() (err error) {
	if f.open, err = os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644); err != nil {
		return err
	}
	about, err := f.open.Stat()
	if err != nil {
		return err
	}
	f.size = about.Size()
	return nil
}

// Write adds one line, its newline included.
func (f *file) Write(line []byte) (int, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if f.size > 0 && f.size+int64(utf8.RuneCount(line)) >= f.largest {
		if err := f.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := f.open.Write(line)
	f.size += int64(n)
	return n, err
}

func (f *file) rotate() error {
	if err := f.open.Close(); err != nil {
		return err
	}
	name := func(i int) string {
		if i == 0 {
			return f.path
		}
		return fmt.Sprintf("%s.%d", f.path, i)
	}
	for i := f.kept - 1; i >= 0; i-- {
		if err := os.Rename(name(i), name(i+1)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return f.reopen()
}

// Close closes the file: nothing more is written.
func (f *file) Close() error {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return f.open.Close()
}
