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
	open    *os.File // nil until the next line opens it
	size    int64
}

func openFile(path string, largest int64, kept int) (*file, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f := &file{path: path, largest: largest, kept: kept}
	return f, f.begin()
}

// begin opens the file to write at its end.
func (f *file) begin() error {
	out, err := os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	about, err := out.Stat()
	if err != nil {
		_ = out.Close()
		return err
	}
	f.open, f.size = out, about.Size()
	return nil
}

// Write adds one line, its newline included. When the files cannot turn, the line is added to the one there is, past
// its size, and the error says why they cannot.
func (f *file) Write(line []byte) (int, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	var stuck error
	if f.open != nil && f.size > 0 && f.size+int64(utf8.RuneCount(line)) >= f.largest {
		stuck = f.turn()
	}
	if f.open == nil {
		if err := f.begin(); err != nil {
			return 0, errors.Join(stuck, err)
		}
		if stuck != nil {
			f.size = 0 // tried again after as much, and not at each line: every try moves the files kept
		}
	}
	n, err := f.open.Write(line)
	f.size += int64(n)
	return n, errors.Join(stuck, err)
}

// turn closes the file and gives each one the name after its own, the first being free then.
func (f *file) turn() error {
	err := f.open.Close()
	f.open = nil
	name := func(i int) string {
		if i == 0 {
			return f.path
		}
		return fmt.Sprintf("%s.%d", f.path, i)
	}
	for i := f.kept - 1; i >= 0; i-- {
		if moved := os.Rename(name(i), name(i+1)); moved != nil && !errors.Is(moved, fs.ErrNotExist) {
			return errors.Join(err, moved)
		}
	}
	return err
}

// Close closes the file: nothing more is written.
func (f *file) Close() error {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if f.open == nil {
		return nil
	}
	return f.open.Close()
}
