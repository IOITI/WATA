package feed

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/IOITI/wata/internal/capital"
)

// A file of quotes is written a gzip member at a time, each of them whole by itself, so that what a stop cut off is known
// and the rest is good. Neither a time nor a name is in their headers: the same quotes give the same bytes.

// packed is how hard the quotes are compressed.
const packed = 6

// readFrom counts what was read of a file. As it gives one byte at a time when asked for one, what reads a member of it
// reads nothing past its end.
type readFrom struct {
	*bufio.Reader
	read   int64
	failed error // the disk's, and no fault of what was read
}

func (r *readFrom) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	return n, r.count(n, err)
}

func (r *readFrom) ReadByte() (byte, error) {
	b, err := r.Reader.ReadByte()
	if err != nil {
		return b, r.count(0, err)
	}
	return b, r.count(1, nil)
}

func (r *readFrom) count(n int, err error) error {
	r.read += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		r.failed = err
	}
	return err
}

// wholeMembers counts the bytes of a file that are whole members. What follows the last one, a member cut off or the zeros
// that a power cut leaves, is not counted.
func wholeMembers(file io.Reader) (whole int64, err error) {
	from := &readFrom{Reader: bufio.NewReaderSize(file, 64<<10)}
	member := new(gzip.Reader)
	for member.Reset(from) == nil {
		member.Multistream(false)
		if _, err := io.Copy(io.Discard, member); err != nil {
			break
		}
		whole = from.read
	}
	return whole, from.failed
}

// repair cuts a file after its last whole member, and gives how many bytes that took off.
func repair(path string) (cut int64, err error) {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	defer func() { _ = file.Close() }()
	is, err := file.Stat()
	if err != nil {
		return 0, err
	}
	whole, err := wholeMembers(file)
	if err != nil {
		return 0, err
	}
	if whole < is.Size() {
		err = file.Truncate(whole)
	}
	return is.Size() - whole, err
}

// addMember writes lines at the end of a file, as one member, after the names of their columns when it is the first. When
// it cannot be written whole, on a full disk, what was is taken off again.
func addMember(path string, lines []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // read by the services beside
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644) //nolint:gosec // the same
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	before, err := file.Stat()
	if err != nil {
		return err
	}
	if before.Size() == 0 {
		lines = append([]byte(quoteColumns), lines...)
	}
	return appendTo(file, before.Size(), lines)
}

// appended is a file that is only added to, and cut back.
type appended interface {
	io.Writer
	Truncate(size int64) error
}

func appendTo(file appended, size int64, lines []byte) error {
	var member bytes.Buffer
	to, err := gzip.NewWriterLevel(&member, packed)
	if err != nil {
		return err
	}
	_, _ = to.Write(lines) // nothing fails in memory
	_ = to.Close()
	if _, err = file.Write(member.Bytes()); err != nil {
		if stays := file.Truncate(size); stays != nil {
			return stays
		}
	}
	return err
}

// finish writes a day again as one member, in the place it has once it is over, and removes the file it was being
// written in. The bytes are then those of its quotes alone, whenever they were written.
func finish(day string) error {
	unfinished, again := day+capital.Unfinished, day+finishing
	if _, err := repair(unfinished); err != nil {
		return err
	}
	if err := oneMember(unfinished, again); err != nil {
		return err
	}
	if err := os.Rename(again, day); err != nil {
		return err
	}
	return os.Remove(unfinished)
}

func oneMember(from, to string) (err error) {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	file, err := os.Create(to)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	member, err := gzip.NewWriterLevel(file, packed)
	if err != nil {
		return err
	}
	content, err := gzip.NewReader(bufio.NewReader(source))
	switch {
	case errors.Is(err, io.EOF): // nothing of it was whole
	case err != nil:
		return err
	default:
		if _, err := io.Copy(member, content); err != nil {
			return err
		}
	}
	return member.Close()
}
