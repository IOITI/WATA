package sampling

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The folders the samples are kept in. The collector keeps them in its own, which no container mounts, and copies them into
// the readers'. That one is in WATA's var/lib, where five containers write as root: the collector, root on the host, never
// reads it (but once, to take the samples kept there before), and writes there only to a name of its own, made by O_EXCL,
// renamed over the old file, so that a link left there is replaced and never written through. It reads only plain files.
const (
	Folder    = "var/lib/disk" // the readers'
	OwnFolder = "var/disk"
)

const (
	lockFile = ".lock"
	mostRead = 64 * 1024 * 1024 // no file of samples comes near it
	keepDays = 14
	// trendLeastDays is under what no pace of the free space is said.
	trendLeastDays = 1.0
)

const folderFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// folder is a folder held open: what is done in it is done below that descriptor, whatever becomes of its path.
type folder struct{ descriptor int }

func (f folder) Close() { _ = unix.Close(f.descriptor) }

func refused(operation, path string, err error) error {
	return &fs.PathError{Op: operation, Path: path, Err: err}
}

// enter opens a folder, its last part without following a link: an error when it is one, or no folder.
func enter(path string) (folder, error) {
	for {
		descriptor, err := unix.Open(path, folderFlags, 0)
		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case err != nil:
			return folder{}, refused("open", path, err)
		}
		return folder{descriptor}, nil
	}
}

// openFolder is enter of a folder made when absent. Its parents are WATA's own: /app/wata/var/lib is each container's mount
// itself, which none of them can replace.
func openFolder(path string, mode os.FileMode) (folder, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return folder{}, err
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil { //nolint:gosec // as Python makes them
		return folder{}, err
	}
	if err := unix.Mkdir(path, uint32(mode)); err != nil && !errors.Is(err, unix.EEXIST) {
		return folder{}, refused("mkdir", path, err)
	}
	return enter(path)
}

// open opens a name of the folder, never through a link.
func (f folder) open(name string, flags int, mode uint32) (*os.File, error) {
	for {
		descriptor, err := unix.Openat(f.descriptor, name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, mode)
		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case err != nil:
			return nil, refused("open", name, err)
		}
		return os.NewFile(uintptr(descriptor), name), nil
	}
}

func (f folder) kind(name string) (mode uint32, size int64, err error) {
	var found unix.Stat_t
	if err := unix.Fstatat(f.descriptor, name, &found, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return 0, 0, refused("stat", name, err)
	}
	return uint32(found.Mode), found.Size, nil //nolint:unconvert // its type differs from a system to another
}

// there says whether the folder has anything at a name, a link included.
func (f folder) there(name string) (bool, error) {
	_, _, err := f.kind(name)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}
	return err == nil, err
}

// read gives a file of the folder whole; false when it is absent, a link, anything but a plain file (a pipe would hold this
// run for good, a device be opened), or larger than samples can be.
func (f folder) read(name string) (string, bool) {
	if mode, _, err := f.kind(name); err != nil || !plain(mode) {
		return "", false
	}
	return f.readOpened(name)
}

func plain(mode uint32) bool { return mode&unix.S_IFMT == unix.S_IFREG }

// readOpened reads a name seen to be a plain file. It may have changed since: what was opened is asked again, and a pipe
// put there is not waited for.
func (f folder) readOpened(name string) (string, bool) {
	file, err := f.open(name, unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", false
	}
	defer func() { _ = file.Close() }()
	var opened unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &opened); err != nil || !plain(uint32(opened.Mode)) || opened.Size > mostRead { //nolint:unconvert,gosec // as above
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(file, mostRead+1))
	if err != nil || len(data) > mostRead {
		return "", false
	}
	return pytext.Decode(data), true
}

// write replaces a name of the folder whole: a new file of a name of its own, made by this run (O_EXCL: never a file that
// was there, nor through a link), then renamed over the name, which replaces a link left there rather than writing through it.
func (f folder) write(name, text string) (err error) {
	var random [8]byte
	_, _ = rand.Read(random[:])
	partial := "." + name + "." + hex.EncodeToString(random[:]) + ".part"
	file, err := f.open(partial, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = unix.Unlinkat(f.descriptor, partial, 0)
		}
	}()
	_, err = file.WriteString(text)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := unix.Renameat(f.descriptor, partial, f.descriptor, name); err != nil {
		return &os.LinkError{Op: "rename", Old: partial, New: name, Err: err}
	}
	return nil
}

// WithTrend is the newest sample with the pace of the free space over the samples kept, not known under a day of them.
func WithTrend(sample *pyjson.Object, samples []disk.Kept) *pyjson.Object {
	var points []disk.Point
	for _, one := range samples {
		holding := disk.HoldingWATA(one.Sample)
		if available, is := pyjson.Real(holding.Get("available")); is {
			points = append(points, disk.Point{At: one.At, Value: available})
		}
	}
	var pace, over any = nil, 0
	if perDay, known := disk.PerDay(points, trendLeastDays); known {
		pace = pynum.RoundInt(perDay)
	}
	if last, _, read := disk.Moment(sample.Get("at")); read && len(samples) > 0 {
		over = pynum.Round(pytime.Seconds(last.Sub(samples[0].At))/86_400, 2)
	}
	return sample.Clone().Set("trend", pyjson.Obj("available_per_day", pace, "over_days", over, "samples", len(samples)))
}

var compact = pyjson.Style{Compact: true}

// Keep adds a sample to those kept in own, the collector's folder, removes those older than 14 days, and returns the newest
// with its trend. While own has no samples yet, those of importedFrom are taken (the readers' folder, where they were kept
// until the collector kept its own), plain files only.
func Keep(own string, sample *pyjson.Object, importedFrom string) (*pyjson.Object, error) {
	held, err := openFolder(own, 0o700)
	if err != nil {
		return nil, err
	}
	defer held.Close()
	text, found := held.read(disk.SamplesFile)
	if !found && importedFrom != "" {
		present, err := held.there(disk.SamplesFile)
		if err != nil {
			return nil, err
		}
		if !present {
			if readers, err := openFolder(importedFrom, 0o755); err == nil {
				text, _ = readers.read(disk.SamplesFile)
				readers.Close()
			}
		}
	}
	at, _, read := disk.Moment(sample.Get("at"))
	if !read {
		return nil, errors.New("Invalid isoformat string: " + pytext.Repr(pytext.Str(sample.Get("at"))))
	}
	since := at.Add(-keepDays * 24 * time.Hour)
	var samples []disk.Kept
	for _, one := range disk.SamplesIn(text) {
		if !one.At.Before(since) {
			samples = append(samples, one)
		}
	}
	samples = append(samples, disk.Kept{At: at, Sample: sample})
	var lines []byte
	for _, one := range samples {
		if lines, err = pyjson.Append(lines, one.Sample, compact); err != nil {
			return nil, err
		}
		lines = append(lines, '\n')
	}
	if err := held.write(disk.SamplesFile, string(lines)); err != nil {
		return nil, err
	}
	latest := WithTrend(sample, samples)
	encoded, err := pyjson.Marshal(latest, compact)
	if err != nil {
		return nil, err
	}
	return latest, held.write(disk.LatestFile, string(encoded))
}

// Publish copies the samples and the newest of own into to, the readers' folder, which is only written.
func Publish(own, to string) error {
	held, err := enter(own)
	if err != nil {
		return err
	}
	names := []string{disk.SamplesFile, disk.LatestFile}
	texts := map[string]string{}
	for _, name := range names {
		if text, found := held.read(name); found {
			texts[name] = text
		}
	}
	held.Close()
	readers, err := openFolder(to, 0o755)
	if err != nil {
		return err
	}
	defer readers.Close()
	for _, name := range names {
		if text, found := texts[name]; found {
			if err := readers.write(name, text); err != nil {
				return err
			}
		}
	}
	return nil
}

// newest is the newest sample of the first of the folders that has one, read as the collector reads its own.
func newest(folders ...string) *pyjson.Object {
	for _, path := range folders {
		held, err := enter(path)
		if err != nil {
			continue
		}
		text, found := held.read(disk.LatestFile)
		held.Close()
		if !found {
			continue
		}
		value, err := pyjson.UnmarshalString(text)
		if latest, is := value.(*pyjson.Object); err == nil && is {
			return latest
		}
	}
	return nil
}
