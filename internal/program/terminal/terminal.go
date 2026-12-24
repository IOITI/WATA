// Package terminal asks what is typed and must not be seen, as Python's getpass does: a password, a code.
package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// ErrEnd is what was to be read from ending before anything was.
var ErrEnd = errors.New("EOF when reading a line")

// Asker reads secrets. The zero value of Device is no terminal of its own: what is typed is then read from In.
type Asker struct {
	Device string // the process's terminal, /dev/tty
	In     *os.File
	Wrong  io.Writer // where it is said that what is typed can be seen
}

// New asks on the terminal the command is run from, or on its input when it has none.
func New(wrong io.Writer) *Asker { return &Asker{Device: "/dev/tty", In: os.Stdin, Wrong: wrong} }

// Secret reads a line with the terminal's echo switched off, and gives it without its end. The echo is switched on again
// however it ends; once ctx is done (Ctrl-C), it gives ctx's error.
func (a *Asker) Secret(ctx context.Context) (string, error) {
	in, after := a.In, a.Wrong
	if a.Device != "" {
		if terminal, err := os.OpenFile(a.Device, os.O_RDWR|unix.O_NOCTTY, 0); err == nil {
			defer terminal.Close()
			in, after = terminal, terminal
		}
	}
	restore, err := silence(int(in.Fd()))
	if err != nil {
		// No terminal, a pipe or a file: it is read as it comes, and said.
		fmt.Fprintln(a.Wrong, "GetPassWarning: Can not control echo on the terminal.")
		fmt.Fprintln(a.Wrong, "Warning: Password input may be echoed.")
		restore = func() {}
	}
	defer restore()

	type read struct {
		line string
		err  error
	}
	done := make(chan read, 1) // left to end with the program when Ctrl-C comes first
	go func() {
		line, err := line(in)
		done <- read{line, err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case got := <-done:
		if got.err == nil {
			fmt.Fprintln(after) // where the line typed, and not seen, would have ended
		}
		return got.line, got.err
	}
}

// line reads one, a byte at a time: what follows it is the next one's.
func line(from io.Reader) (string, error) {
	var text strings.Builder
	var one [1]byte
	for {
		n, err := from.Read(one[:])
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			text.WriteByte(one[0])
		}
		if errors.Is(err, io.EOF) {
			if text.Len() == 0 {
				return "", ErrEnd
			}
			break
		}
		if err != nil {
			return "", err
		}
	}
	if !utf8.ValidString(text.String()) {
		return "", errors.New("what was typed is not UTF-8 text")
	}
	return text.String(), nil
}

// silence switches a terminal's echo off, what was typed before thrown away, and gives what switches it on again. It fails
// for what is no terminal.
func silence(fd int) (restore func(), err error) {
	before, err := unix.IoctlGetTermios(fd, getSettings)
	if err != nil {
		return nil, err
	}
	without := *before
	without.Lflag &^= unix.ECHO
	if err := unix.IoctlSetTermios(fd, setSettings, &without); err != nil {
		return nil, err
	}
	return func() { _ = unix.IoctlSetTermios(fd, setSettings, before) }, nil
}
