// Package plain opens files and folders in the places that containers write to as root.
//
// A link left there would lead the server's own programs, root too, to any other of its files: read, written over or removed.
// A named pipe would hold them for good. Here each folder of a path is opened in the one before it, none of them a link, and a
// file is one.
package plain

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// ErrNot is what is something else than a file.
var ErrNot = errors.New("not a plain file")

// ErrNoFolder is what is something else than a folder, a link to one among them.
var ErrNoFolder = errors.New("no folder, or a link to one")

// opened calls open until no signal cuts it short.
func opened(path string, open func() (int, error)) (*os.File, error) {
	for {
		descriptor, err := open()
		switch {
		case errors.Is(err, unix.EINTR):
		case err != nil:
			return nil, &os.PathError{Op: "open", Path: path, Err: err}
		default:
			return os.NewFile(uintptr(descriptor), path), nil
		}
	}
}

// Folder opens a folder, each part of its path in the one before it, and none of them a link: a container that may write one of
// them cannot turn the path to another folder of the server. The base itself is the caller's.
func Folder(base string, parts ...string) (*os.File, error) {
	const asFolder = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC
	folder, err := opened(base, func() (int, error) { return unix.Open(base, asFolder, 0) })
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		within, err := opened(part, func() (int, error) {
			return unix.Openat(int(folder.Fd()), part, asFolder|unix.O_NOFOLLOW, 0)
		})
		_ = folder.Close()
		if err != nil {
			return nil, err
		}
		folder = within
	}
	return folder, nil
}

// Root opens a folder as Folder does, to work in it: what is done there by a name alone leads out of it through no link.
func Root(base string, parts ...string) (*os.Root, error) {
	folder, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		within, err := In(folder, part)
		_ = folder.Close()
		if err != nil {
			return nil, err
		}
		folder = within
	}
	return folder, nil
}

// In opens a folder of another one by its name there, unless it is a link. What was looked at is what is opened, whoever puts
// something else in its place meanwhile.
func In(folder *os.Root, name string) (*os.Root, error) {
	about, err := folder.Lstat(name)
	if err != nil {
		return nil, err
	}
	refused := &os.PathError{Op: "open", Path: filepath.Join(folder.Name(), name), Err: ErrNoFolder}
	if !about.IsDir() {
		return nil, refused
	}
	within, err := folder.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := within.Stat(".")
	if err == nil && !os.SameFile(about, opened) {
		err = refused
	}
	if err != nil {
		_ = within.Close()
		return nil, err
	}
	return within, nil
}

// File opens a file of a folder by its name there to read it, only if it is a plain one and no link.
func File(folder *os.Root, name string) (*os.File, error) {
	about, err := folder.Lstat(name)
	if err != nil {
		return nil, err
	}
	at := filepath.Join(folder.Name(), name)
	if !about.Mode().IsRegular() || name != filepath.Base(name) {
		return nil, &os.PathError{Op: "open", Path: at, Err: ErrNot}
	}
	itself, err := folder.Open(".")
	if err != nil {
		return nil, err
	}
	defer itself.Close()
	return checked(opened(at, func() (int, error) {
		return unix.Openat(int(itself.Fd()), name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	}))
}

// Link has a file of a folder be in another folder too, under a name there. A link is not followed: it would be that itself.
func Link(from *os.Root, name string, to *os.Root, as string) error {
	here, err := from.Open(".")
	if err != nil {
		return err
	}
	defer here.Close()
	there, err := to.Open(".")
	if err != nil {
		return err
	}
	defer there.Close()
	if err := unix.Linkat(int(here.Fd()), name, int(there.Fd()), as, 0); err != nil {
		return &os.LinkError{Op: "link", Old: filepath.Join(from.Name(), name), New: filepath.Join(to.Name(), as), Err: err}
	}
	return nil
}

// Open opens a file to read it, only if it is a plain one, and no link unless the caller follows them. It is looked at before
// it is opened, since a pipe that is opened waits for whoever writes to it, and again once it is.
func Open(path string, follow bool) (*os.File, error) {
	look, flags := os.Lstat, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW
	if follow {
		look, flags = os.Stat, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC
	}
	about, err := look(path)
	if err != nil {
		return nil, err
	}
	if !about.Mode().IsRegular() {
		return nil, ErrNot
	}
	return checked(opened(path, func() (int, error) { return unix.Open(path, flags, 0) }))
}

func checked(file *os.File, err error) (*os.File, error) {
	if err != nil {
		return nil, err
	}
	about, err := file.Stat()
	if err == nil && !about.Mode().IsRegular() {
		err = ErrNot
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// Read reads such a file whole. One that holds more than most is an error too: it is not what it should be.
func Read(path string, follow bool, most int64) ([]byte, error) {
	file, err := Open(path, follow)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	text, err := io.ReadAll(io.LimitReader(file, most+1))
	if err == nil && int64(len(text)) > most {
		err = errors.New("The file holds more than it ever should.")
	}
	if err != nil {
		return nil, err
	}
	return text, nil
}
