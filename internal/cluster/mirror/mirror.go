// Package mirror has a server hold the files of the one that leads: its settings and keys, what the console keeps, the
// backtests, the history of prices. The database is copied otherwise (internal/cluster/replica).
//
// Everything is done below WATA's folder through os.Root: containers write in some of these folders as root, and no link that one
// of them left leads out of it. Only the folders named here are read or written, whatever the other server says.
package mirror

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Set is files that are copied together.
type Set struct {
	Name  string
	Every time.Duration
	in    []string // folders, or files
	but   []string // what each server has of its own there, and what is made again
}

// Sets are all that is copied.
var Sets = []Set{
	{Name: "settings", Every: 2 * time.Second,
		in:  []string{"etc", "keys", "var/lib/admin", "var/lib/saxo_auth", "var/lib/web_server", "var/lib/trade", "var/log/wata-admin/audit.jsonl"},
		but: []string{"etc/rabbitmq", "var/lib/admin/deploy"}},
	{Name: "history", Every: time.Minute,
		in:  []string{"var/lib/backtests", "var/lib/price_history", "var/lib/price_export"},
		but: []string{"var/lib/backtests/_signal_cache", "var/lib/backtests/_studies"}},
}

// Of gives the set of a name.
func Of(name string) (Set, bool) {
	i := slices.IndexFunc(Sets, func(s Set) bool { return s.Name == name })
	if i < 0 {
		return Set{}, false
	}
	return Sets[i], true
}

// File is one file as it is on a server.
type File struct {
	Path string      `json:"p"`
	Size int64       `json:"s"`
	At   int64       `json:"m"` // when it was written, in nanoseconds
	Mode fs.FileMode `json:"o"`
}

// Listing is what a server has of a set. What is not under one of the places it found is left alone by the others.
type Listing struct {
	Found []string `json:"found"`
	Files []File   `json:"files"`
}

func under(name, folder string) bool { return name == folder || strings.HasPrefix(name, folder+"/") }

func anyOver(name string, folders []string) bool {
	return slices.ContainsFunc(folders, func(one string) bool { return under(name, one) })
}

// holds says whether a file is one of the set's. What is being written, and what locks, is a server's own.
func (s Set) holds(name string) bool {
	base := path.Base(name)
	return fs.ValidPath(name) && anyOver(name, s.in) && !anyOver(name, s.but) &&
		!strings.HasSuffix(base, ".part") && !strings.HasSuffix(base, ".lock") && !strings.HasSuffix(base, ".tmp") && !strings.HasPrefix(base, partOf)
}

const partOf = ".wata-copy-"

// List gives what there is of a set below a folder.
func (s Set) List(base string) (l Listing, err error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return l, err
	}
	defer root.Close()
	files := root.FS()
	for _, one := range s.in {
		if _, err := root.Lstat(one); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return l, err
		}
		l.Found = append(l.Found, one)
		err := fs.WalkDir(files, one, func(name string, at fs.DirEntry, err error) error {
			switch {
			case errors.Is(err, fs.ErrNotExist):
				return nil // gone meanwhile
			case err != nil:
				return err
			case at.IsDir() && anyOver(name, s.but):
				return fs.SkipDir
			case !at.Type().IsRegular() || !s.holds(name):
				return nil
			}
			info, err := at.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			} else if err != nil {
				return err
			}
			l.Files = append(l.Files, File{Path: name, Size: info.Size(), At: info.ModTime().UnixNano(), Mode: info.Mode().Perm()})
			return nil
		})
		if err != nil {
			return l, err
		}
	}
	return l, nil
}

// Open opens one file of the sets, to be sent.
func Open(base, name string) (*os.File, error) {
	if !slices.ContainsFunc(Sets, func(s Set) bool { return s.holds(name) }) {
		return nil, fmt.Errorf("%q is not among the files that are copied.", name)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, errors.Join(fmt.Errorf("%q is no plain file.", name), err)
	}
	return file, nil
}

// Take makes what is below a folder what another server lists: what differs is fetched, what the other has no more is removed. A
// file that cannot be had keeps none of the others back; it is among what is said to have failed.
func (s Set) Take(ctx context.Context, base string, theirs Listing, still func() error, fetch func(ctx context.Context, name string) (io.ReadCloser, error)) (changed int, err error) {
	own, err := s.List(base)
	if err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	here := map[string]File{}
	for _, one := range own.Files {
		here[one.Path] = one
	}
	var failed []error
	wanted := map[string]bool{}
	for _, one := range theirs.Files {
		if !s.holds(one.Path) {
			return changed, fmt.Errorf("The other server lists %q, which is not to be copied.", one.Path)
		}
		wanted[one.Path] = true
		one.Mode = one.Mode.Perm()
		if here[one.Path] == one {
			continue
		}
		if err := still(); err != nil {
			return changed, err
		}
		if err := take(ctx, root, one, fetch); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", one.Path, err))
			continue
		}
		changed++
	}
	for _, one := range own.Files {
		if wanted[one.Path] || !anyOver(one.Path, theirs.Found) {
			continue
		}
		if err := still(); err != nil {
			return changed, err
		}
		if err := root.Remove(one.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
			continue
		}
		changed++
		// The folders that it leaves empty go too: a run is a folder, and one without files would still be listed.
		for folder := path.Dir(one.Path); !slices.Contains(s.in, folder) && folder != "."; folder = path.Dir(folder) {
			if root.Remove(folder) != nil {
				break
			}
		}
	}
	if len(failed) > 3 {
		failed = append(failed[:3], fmt.Errorf("and %d more", len(failed)-3))
	}
	return changed, errors.Join(failed...)
}

func take(ctx context.Context, root *os.Root, one File, fetch func(ctx context.Context, name string) (io.ReadCloser, error)) error {
	folder := path.Dir(one.Path)
	if err := root.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	from, err := fetch(ctx, one.Path)
	if err != nil {
		return err
	}
	defer from.Close()
	part := path.Join(folder, partOf+rand.Text())
	file, err := root.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// As long as it was when it was listed: what was added since comes with the next listing.
	size, err := io.Copy(file, io.LimitReader(from, one.Size))
	if err == nil && size != one.Size {
		err = errors.New("It changed as it was read.")
	}
	err = errors.Join(err, file.Chmod(one.Mode), file.Sync(), file.Close())
	if err == nil {
		at := time.Unix(0, one.At)
		err = root.Chtimes(part, at, at)
	}
	if err == nil {
		err = root.Rename(part, one.Path)
	}
	if err != nil {
		_ = root.Remove(part)
	}
	return err
}
