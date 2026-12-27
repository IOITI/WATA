// Package mirror has a server hold the files of the one that leads: its settings and keys, what the console keeps, the
// backtests, the history of prices. The database is copied otherwise (internal/cluster/replica).
//
// Containers write in some of these folders as root. Each folder is opened in the one before it and none of them is a link
// (internal/plain), so that nothing is read, written or removed but where its name says. Only the folders named here are, whatever
// the other server says.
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
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/plain"
)

// Set is files that are copied together.
type Set struct {
	Name  string
	Every time.Duration
	in    []string // folders, or files
	but   []string // what each server has of its own there, and what is made again
	grows []string // folders where the day's file is only ever added to, under the name of one that is being written
}

// Sets are all that is copied.
var Sets = []Set{
	{Name: "settings", Every: 2 * time.Second,
		in:  []string{"etc", "keys", "var/lib/admin", "var/lib/saxo_auth", "var/lib/web_server", "var/lib/trade", "var/log/wata-admin/audit.jsonl"},
		but: []string{"etc/rabbitmq", "var/lib/admin/deploy"}},
	{Name: "history", Every: time.Minute,
		in:    []string{"var/lib/backtests", "var/lib/price_history", "var/lib/price_export"},
		but:   []string{"var/lib/backtests/_signal_cache", "var/lib/backtests/_studies"},
		grows: []string{"var/lib/price_history/capital/quotes"}},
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
	Path string      `json:"p,omitempty"`
	Size int64       `json:"s"`
	At   int64       `json:"m"` // when it was written, in nanoseconds
	Mode fs.FileMode `json:"o"`
}

func fileOf(name string, is fs.FileInfo) File {
	return File{Path: name, Size: is.Size(), At: is.ModTime().UnixNano(), Mode: is.Mode().Perm()}
}

// Listing is what a server has of a set. The others leave alone what they have that is not under one of the places it found, or
// that is under what it could not list.
type Listing struct {
	Found []string `json:"found"`
	Files []File   `json:"files"`
	Odd   []string `json:"odd,omitempty"` // what is no plain file, a link for one: it is not copied

	left []string // the parts of files that were on their way as an agent was ended
}

// ErrGone is a file that the other server has no more: it was listed a moment ago.
var ErrGone = errors.New("the other server has it no more")

func under(name, folder string) bool { return name == folder || strings.HasPrefix(name, folder+"/") }

func anyOver(name string, folders []string) bool {
	return slices.ContainsFunc(folders, func(one string) bool { return under(name, one) })
}

const partOf = ".wata-copy-"

// unfinished says whether a name is that of what is being written, or of what locks: they are a server's own.
func unfinished(name string) bool {
	return strings.HasPrefix(name, partOf) ||
		slices.ContainsFunc([]string{".part", ".coming", ".tmp", ".lock"}, func(end string) bool { return strings.HasSuffix(name, end) })
}

// holds says whether a file or a folder is one of the set's.
func (s Set) holds(name string) bool {
	if !fs.ValidPath(name) || !anyOver(name, s.in) || anyOver(name, s.but) {
		return false
	}
	last := path.Base(name)
	grown := strings.HasSuffix(last, ".csv.gz.part") && anyOver(name, s.grows)
	for one := range strings.SplitSeq(path.Dir(name), "/") {
		if unfinished(one) {
			return false
		}
	}
	return grown || !unfinished(last)
}

// folderOf opens a folder below another one, each part of its path in the one before it and none of them a link. made has those
// that are not there made.
func folderOf(base, name string, made bool) (*os.Root, error) {
	folder, err := os.OpenRoot(base)
	if err != nil || name == "." {
		return folder, err
	}
	for part := range strings.SplitSeq(name, "/") {
		if made {
			err = folder.Mkdir(part, 0o755)
		}
		var within *os.Root
		if err == nil || errors.Is(err, fs.ErrExist) {
			within, err = plain.In(folder, part)
		}
		_ = folder.Close()
		if err != nil {
			return nil, err
		}
		folder = within
	}
	return folder, nil
}

// List gives what there is of a set below a folder.
func (s Set) List(base string) (l Listing, err error) {
	for _, one := range s.in {
		if err := s.finds(base, one, &l); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return l, err
		}
	}
	return l, nil
}

func (s Set) finds(base, one string, l *Listing) error {
	folder, err := folderOf(base, path.Dir(one), false)
	if err != nil {
		return err
	}
	defer folder.Close()
	switch is, err := folder.Lstat(path.Base(one)); {
	case err != nil:
		return err
	case !is.IsDir() && !is.Mode().IsRegular():
		return fmt.Errorf("%s is a link, or no file: what it leads to is not copied.", one)
	}
	l.Found = append(l.Found, one)
	return s.lists(folder, one, l)
}

// lists adds a file to a listing, or all that is in a folder. The one that it stands in is open.
func (s Set) lists(in *os.Root, name string, l *Listing) error {
	is, err := in.Lstat(path.Base(name))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil // gone meanwhile
	case err != nil:
		return err
	case strings.HasPrefix(path.Base(name), partOf) && is.Mode().IsRegular():
		l.left = append(l.left, name)
		return nil
	case !s.holds(name):
		return nil
	case is.Mode().IsRegular():
		l.Files = append(l.Files, fileOf(name, is))
		return nil
	case !is.IsDir():
		l.Odd = append(l.Odd, name)
		return nil
	}
	folder, err := plain.In(in, path.Base(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer folder.Close()
	itself, err := folder.Open(".")
	if err != nil {
		return err
	}
	names, err := itself.Readdirnames(-1)
	_ = itself.Close()
	if err != nil {
		return err
	}
	slices.Sort(names)
	for _, one := range names {
		if err := s.lists(folder, path.Join(name, one), l); err != nil {
			return err
		}
	}
	return nil
}

// Open opens one file of the sets to be sent, and says what it is: by now it may be another one than was listed.
func Open(base, name string) (*os.File, File, error) {
	if !slices.ContainsFunc(Sets, func(s Set) bool { return s.holds(name) }) {
		return nil, File{}, fmt.Errorf("%q is not among the files that are copied.", name)
	}
	folder, err := folderOf(base, path.Dir(name), false)
	if err != nil {
		return nil, File{}, err
	}
	defer folder.Close()
	file, err := plain.File(folder, path.Base(name))
	if err != nil {
		return nil, File{}, err
	}
	is, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, File{}, err
	}
	return file, fileOf(name, is), nil
}

// Copy is how a server takes the files of another one.
type Copy struct {
	Into  string // WATA's folder here
	Aside string // where what this server has of its own is kept as it is replaced or removed, "" for nowhere
	// Still says why the copy is not to go on, nil while it is.
	Still func() error
	// Fetch gives a file as the other server has it by now, and says what it is; ErrGone when there is none any more.
	Fetch func(ctx context.Context, name string) (File, io.ReadCloser, error)
	// Once is what the other server listed before, where it may lack some of the files: of all that it does not list now, only that
	// was removed there. nil where it has them all.
	Once map[string]bool
}

// Done is what a copy came to.
type Done struct {
	Changed int
	Aside   int // of these, the files of this server's own that were kept beside
}

// Take makes what there is of a set here what another server lists: what differs is fetched, what the other has no more is
// removed. A file that cannot be had keeps none of the others back; it is among what is said to have failed.
func (s Set) Take(ctx context.Context, theirs Listing, c Copy) (done Done, err error) {
	own, err := s.List(c.Into)
	if err != nil {
		return done, err
	}
	for _, one := range own.left { // one copy of a set is made at a time: these are of none, and kept nowhere
		if _, err := (Copy{Into: c.Into}).removes(one); err != nil {
			return done, err
		}
	}
	here := map[string]File{}
	for _, one := range own.Files {
		here[one.Path] = one
	}
	var failed []error
	counts := func(name string, kept bool, err error) {
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", name, err))
			return
		}
		done.Changed++
		if kept {
			done.Aside++
		}
	}
	wanted := map[string]bool{}
	for _, one := range theirs.Files {
		if !s.holds(one.Path) {
			return done, fmt.Errorf("The other server lists %q, which is not to be copied.", one.Path)
		}
		wanted[one.Path] = true
		one.Mode = one.Mode.Perm()
		had, is := here[one.Path]
		if is && had == one {
			continue
		}
		if err := c.Still(); err != nil {
			return done, err
		}
		if had.Mode = one.Mode; is && had == one {
			counts(one.Path, false, c.sets(one))
			continue
		}
		if kept, err := c.takes(ctx, one.Path); !errors.Is(err, ErrGone) {
			counts(one.Path, kept, err)
		}
	}
	for _, one := range own.Files {
		if wanted[one.Path] || !anyOver(one.Path, theirs.Found) || anyOver(one.Path, theirs.Odd) || c.Once != nil && !c.Once[one.Path] {
			continue
		}
		if err := c.Still(); err != nil {
			return done, err
		}
		kept, err := c.removes(one.Path)
		if err == nil {
			s.tidies(c.Into, path.Dir(one.Path))
		}
		counts(one.Path, kept, err)
	}
	if len(failed) > 3 {
		failed = append(failed[:3], fmt.Errorf("and %d more", len(failed)-3))
	}
	return done, errors.Join(failed...)
}

// takes puts a file as the other server has it by now in the place of this one's, whole or not at all.
func (c Copy) takes(ctx context.Context, name string) (kept bool, err error) {
	is, from, err := c.Fetch(ctx, name)
	if err != nil {
		return false, err
	}
	defer from.Close()
	folder, err := folderOf(c.Into, path.Dir(name), true)
	if err != nil {
		return false, err
	}
	defer folder.Close()
	part := partOf + rand.Text()
	file, err := folder.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false, err
	}
	size, err := io.Copy(file, io.LimitReader(from, is.Size))
	if err == nil && size != is.Size {
		err = errors.New("It changed as it was read.")
	}
	err = errors.Join(err, file.Chmod(is.Mode.Perm()), file.Sync(), file.Close())
	if err == nil {
		at := time.Unix(0, is.At)
		err = folder.Chtimes(part, at, at)
	}
	if err == nil {
		err = c.Still() // a server that takes the lead meanwhile has its own from there on
	}
	if err == nil {
		kept, err = c.keeps(folder, name)
	}
	if err == nil {
		err = folder.Rename(part, path.Base(name))
	}
	if err != nil {
		_ = folder.Remove(part)
	}
	return kept, err
}

// sets gives a file, which is the other server's but for that, the mode it has there.
func (c Copy) sets(one File) error {
	folder, err := folderOf(c.Into, path.Dir(one.Path), false)
	if err != nil {
		return err
	}
	defer folder.Close()
	file, err := plain.File(folder, path.Base(one.Path))
	if err != nil {
		return err
	}
	return errors.Join(file.Chmod(one.Mode), file.Close())
}

func (c Copy) removes(name string) (kept bool, err error) {
	folder, err := folderOf(c.Into, path.Dir(name), false)
	if err != nil {
		return false, err
	}
	defer folder.Close()
	if kept, err = c.keeps(folder, name); err != nil {
		return false, err
	}
	if err := folder.Remove(path.Base(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return kept, err
	}
	return kept, nil
}

// tidies removes the folders that a file leaves empty: a run is a folder, and one without files would still be listed.
func (s Set) tidies(base, name string) {
	for ; !slices.Contains(s.in, name) && name != "."; name = path.Dir(name) {
		folder, err := folderOf(base, path.Dir(name), false)
		if err != nil {
			return
		}
		err = folder.Remove(path.Base(name))
		_ = folder.Close()
		if err != nil {
			return
		}
	}
}

// keeps has what this server has of a file be beside too, where that is wanted: it may hold what no other server does. What
// was put there before stays: it is what this server had, and what is replaced now came from the other one.
func (c Copy) keeps(folder *os.Root, name string) (bool, error) {
	if c.Aside == "" {
		return false, nil
	}
	is, err := folder.Lstat(path.Base(name))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !is.Mode().IsRegular() {
		return false, nil
	} else if err != nil {
		return false, err
	}
	at := filepath.Join(c.Aside, filepath.FromSlash(path.Dir(name)))
	if err := os.MkdirAll(at, 0o700); err != nil {
		return false, err
	}
	beside, err := os.OpenRoot(at)
	if err != nil {
		return false, err
	}
	defer beside.Close()
	err = plain.Link(folder, path.Base(name), beside, path.Base(name))
	if errors.Is(err, syscall.EXDEV) { // on another disk
		err = copied(folder, beside, path.Base(name))
	}
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	return err == nil, err
}

func copied(from, to *os.Root, name string) error {
	source, err := plain.File(from, name)
	if err != nil {
		return err
	}
	defer source.Close()
	file, err := to.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, source)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		_ = to.Remove(name)
	}
	return err
}
