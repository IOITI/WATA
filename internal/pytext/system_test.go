package pytext

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

// The numbers of the system's errors are not those of the machine that asked Python.
var numbered = regexp.MustCompile(`^\[Errno \d+\]`)

func TestAnErrorOfTheSystemIsSaidAsPythonSaysIt(t *testing.T) {
	numbers := map[string]syscall.Errno{
		"ENOENT": syscall.ENOENT, "EEXIST": syscall.EEXIST, "EISDIR": syscall.EISDIR, "ENOTDIR": syscall.ENOTDIR,
		"EACCES": syscall.EACCES, "EPERM": syscall.EPERM, "EAGAIN": syscall.EAGAIN, "EINTR": syscall.EINTR,
		"ECHILD": syscall.ECHILD, "ESRCH": syscall.ESRCH, "EPIPE": syscall.EPIPE, "ECONNREFUSED": syscall.ECONNREFUSED,
		"ECONNRESET": syscall.ECONNRESET, "EINVAL": syscall.EINVAL, "EIO": syscall.EIO, "EMFILE": syscall.EMFILE,
		"ENOSPC": syscall.ENOSPC, "EROFS": syscall.EROFS, "ENOTEMPTY": syscall.ENOTEMPTY, "ENETUNREACH": syscall.ENETUNREACH,
		"EHOSTUNREACH": syscall.EHOSTUNREACH, "EXDEV": syscall.EXDEV,
	}
	type question struct{ Name, Kind, Text string }
	reference.Each(t, "system", func(c question) error {
		number := numbers[c.Name]
		want := strings.Replace(c.Text, "[Errno N]", fmt.Sprintf("[Errno %d]", int(number)), 1)
		errs := []error{number, os.NewSyscallError("connect", number)}
		if number != syscall.EISDIR { // of which Python knows as it opens a file, and never later
			errs = append(errs, &fs.PathError{Op: "write", Path: "/x", Err: number}) // whose name Python does not know
		}
		for _, err := range errs {
			if kind, text := OSErrorKind(fmt.Errorf("wrapped: %w", err)); kind != c.Kind || text != want {
				return reference.Different(c.Name, kind+": "+text, c.Kind+": "+want)
			}
		}
		return nil
	})
	if kind, text := OSErrorKind(errors.New("something else")); kind != "" || text != "" {
		t.Errorf("an error of no system is said %q, %q", kind, text)
	}
}

func TestAnErrorOnAFileNamesIt(t *testing.T) {
	folder := t.TempDir()
	if err := errors.Join(
		os.Mkdir(filepath.Join(folder, "days"), 0o755), os.WriteFile(filepath.Join(folder, "it's written"), nil, 0o644),
	); err != nil {
		t.Fatal(err)
	}
	does := map[string]func(path, other string) error{
		"open": func(path, _ string) error { _, err := os.ReadFile(path); return err },
		"write": func(path, _ string) error {
			_, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
			return err
		},
		"mkdir":    func(path, _ string) error { return os.Mkdir(path, 0o755) },
		"remove":   func(path, _ string) error { return os.Remove(path) },
		"rename":   os.Rename,
		"list":     func(path, _ string) error { _, err := os.ReadDir(path); return err },
		"stat":     func(path, _ string) error { _, err := os.Stat(path); return err },
		"truncate": func(path, _ string) error { return os.Truncate(path, 0) },
	}
	type question struct{ Does, Path, Other, Kind, Text string }
	reference.Each(t, "files", func(c question) error {
		kind, text := OSErrorKind(does[c.Does](filepath.Join(folder, c.Path), filepath.Join(folder, c.Other)))
		text = strings.ReplaceAll(numbered.ReplaceAllString(text, "[Errno N]"), folder, "FOLDER")
		if kind != c.Kind || text != c.Text {
			return reference.Different(c.Does+" "+c.Path, kind+": "+text, c.Kind+": "+c.Text)
		}
		return nil
	})
}
