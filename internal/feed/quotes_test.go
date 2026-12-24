package feed

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheWholeMembersArePythons(t *testing.T) {
	reference.Each(t, "members", func(c struct {
		Content string
		Whole   int64
	}) error {
		content, err := base64.StdEncoding.DecodeString(c.Content)
		if err != nil {
			return err
		}
		whole, err := wholeMembers(bytes.NewReader(content))
		if err != nil || whole != c.Whole {
			return reference.Different(fmt.Sprintf("whole bytes of %d (%v)", len(content), err), whole, c.Whole)
		}
		return nil
	})
}

// quoted are the files of the quotes of one instrument, in a test's folder.
type quoted struct {
	*quoteFiles
	t     *testing.T
	lines bytes.Buffer // of the log
}

func filesOf(t *testing.T, folder string, keep int) *quoted {
	q := &quoted{t: t}
	log := slog.New(slog.NewTextHandler(&q.lines, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.MessageKey {
			return a
		}
		return slog.Attr{}
	}}))
	q.quoteFiles = newQuoteFiles(folder, keep, log)
	return q
}

// quote takes one received now.
func (q *quoted) quote(bid float64) {
	now := time.Now()
	q.take("us100", now.UnixMilli(), capital.Quote{Epic: "US100", Bid: bid, Ask: bid + 1, Quoted: now.Add(-40 * time.Millisecond)})
}

func (q *quoted) day(day string) string {
	return filepath.Join(q.prices, "capital/quotes/us100", day+".csv.gz")
}

// holds reads a file, whose members must all be whole.
func (q *quoted) holds(file string) string {
	q.t.Helper()
	content, err := os.ReadFile(file)
	if err != nil {
		q.t.Fatal(err)
	}
	held, whole := unzipped(content)
	if !whole {
		q.t.Fatalf("%s holds a member cut off", file)
	}
	return string(held)
}

// newYear is where the clock of a test begins.
const newYear = "2000-01-01"

func ms(after time.Duration) int64 { return 946_684_800_000 + after.Milliseconds() }

func TestAFinishedDayIsTheBytesOfItsQuotesAlone(t *testing.T) {
	var finished [][]byte
	for _, writes := range []int{1, 60} {
		synctest.Test(t, func(t *testing.T) {
			q := filesOf(t, t.TempDir(), 0)
			for second := range 60 {
				q.quote(25000 + float64(second)/10)
				if second%(60/writes) == 0 {
					q.write()
				}
				time.Sleep(time.Second)
			}
			q.closed("us100", ms(time.Minute))
			q.write()
			lines := q.holds(q.day(newYear) + ".part")
			time.Sleep(24*time.Hour + settled - time.Since(time.UnixMilli(ms(0))) - time.Millisecond)
			q.write()
			if _, err := os.Stat(q.day(newYear)); err == nil {
				t.Error("finished before its time")
			}
			time.Sleep(time.Millisecond)
			q.write()
			q.close()
			if _, err := os.Stat(q.day(newYear) + ".part"); err == nil {
				t.Error("the file it was written in is still there")
			}
			content, err := os.ReadFile(q.day(newYear))
			if err != nil {
				t.Fatal(err)
			}
			finished = append(finished, content)
			if held := q.holds(q.day(newYear)); held != lines || strings.Count(held, "\n") != 62 || !strings.HasPrefix(held, quoteColumns+"946684800000,946684799960,25000.0,25001.0\n") {
				t.Errorf("it holds %q", held)
			}
			one, err := gzip.NewReader(bytes.NewReader(content))
			if err != nil {
				t.Fatal(err)
			}
			one.Multistream(false)
			if text, err := io.ReadAll(one); err != nil || string(text) != lines || one.Name != "" || !one.ModTime.IsZero() {
				t.Errorf("not one member without a name nor a time: %q, %v, %v", one.Name, one.ModTime, err)
			}
			if did, _ := q.figures(); did.finished != newYear {
				t.Errorf("the last day finished is said to be %q", did.finished)
			}
		})
	}
	if !bytes.Equal(finished[0], finished[1]) {
		t.Error("the same quotes gave other bytes, written minute by minute")
	}
}

func TestADayWaitsForItsOwnMidnight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := filesOf(t, t.TempDir(), 0)
		time.Sleep(24*time.Hour - time.Second)
		q.quote(1)
		time.Sleep(2 * time.Second)
		q.quote(2)
		q.write()
		q.close()
		for _, day := range []string{newYear, "2000-01-02"} {
			if held := q.holds(q.day(day) + ".part"); strings.Count(held, "\n") != 2 {
				t.Errorf("%s holds %q", day, held)
			}
		}
		if did, _ := q.figures(); did.written[pytime.NewDate(2000, 1, 2)] != 1 {
			t.Errorf("written: %v", did.written)
		}
	})
}

// halfFull is a file on a disk that has room for a part of what is written.
type halfFull struct {
	held        []byte
	room        int
	stuck, fine bool
}

func (f *halfFull) Write(p []byte) (int, error) {
	if f.fine {
		f.held = append(f.held, p...)
		return len(p), nil
	}
	f.held = append(f.held, p[:f.room]...)
	return f.room, syscall.ENOSPC
}

func (f *halfFull) Truncate(size int64) error {
	if f.stuck {
		return syscall.EIO
	}
	f.held = f.held[:size]
	return nil
}

func TestAWriteThatFailsIsTakenOffAgain(t *testing.T) {
	file := &halfFull{held: []byte("what was there"), room: 9}
	if err := appendTo(file, int64(len(file.held)), []byte("1,,1.0,2.0\n")); !errors.Is(err, syscall.ENOSPC) || string(file.held) != "what was there" {
		t.Errorf("%v, and it holds %q", err, file.held)
	}
	file.stuck = true
	if err := appendTo(file, int64(len(file.held)), []byte("1,,1.0,2.0\n")); !errors.Is(err, syscall.EIO) || len(file.held) != len("what was there")+9 {
		t.Errorf("%v, and it holds %q: said by what kept it from being taken off", err, file.held)
	}
}

// The lines of a file that cannot be written wait, before those that came since, and are written once.
func TestLinesThatCannotBeWrittenWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := filesOf(t, t.TempDir(), 0)
		q.quote(1)
		q.write()
		unfinished := q.day(newYear) + ".part"
		whole, err := os.ReadFile(unfinished)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.Remove(unfinished), os.Mkdir(unfinished, 0o755)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		q.quote(2)
		q.write()
		q.write()
		if did, waiting := q.figures(); did.err != "IsADirectoryError: [Errno 21] Is a directory: '"+unfinished+"'" || waiting != len("946684801000,946684800960,2.0,3.0\n") {
			t.Errorf("%q, %d bytes wait", did.err, waiting)
		}
		if said := strings.Count(q.lines.String(), "their lines wait for the next write"); said != 1 {
			t.Errorf("said %d times", said)
		}
		// It holds half of a member by then, that a write which could not be taken off left.
		if err := errors.Join(os.Remove(unfinished), os.WriteFile(unfinished, append(whole, whole[:15]...), 0o644)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		q.quote(3)
		q.write()
		q.close()
		if held := q.holds(unfinished); held != quoteColumns+"946684800000,946684799960,1.0,2.0\n946684801000,946684800960,2.0,3.0\n946684802000,946684801960,3.0,4.0\n" {
			t.Errorf("it holds %q", held)
		}
		if did, waiting := q.figures(); did.err != "" || waiting != 0 {
			t.Errorf("%q, %d bytes wait", did.err, waiting)
		}
	})
}

// A day that is over while a line of it could not be written is finished once it is, and holds it.
func TestADayIsFinishedWithTheLinesThatWaited(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in any file")
	}
	synctest.Test(t, func(t *testing.T) {
		q := filesOf(t, t.TempDir(), 0)
		q.quote(1)
		q.write()
		unfinished := q.day(newYear) + ".part"
		if err := os.Chmod(unfinished, 0o400); err != nil {
			t.Fatal(err)
		}
		q.quote(2)
		time.Sleep(25 * time.Hour)
		q.write()
		if _, err := os.Stat(q.day(newYear)); err == nil {
			t.Error("the day is finished without the line that waits")
		}
		if err := os.Chmod(unfinished, 0o600); err != nil {
			t.Fatal(err)
		}
		q.write()
		q.close()
		if held := q.holds(q.day(newYear)); strings.Count(held, "\n") != 3 {
			t.Errorf("the day holds %q", held)
		}
	})
}

// Memory is bounded: past it the newest quotes are dropped, and so are those that could not be written.
func TestTooManyQuotesAreDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := filesOf(t, t.TempDir(), 0)
		const line = len("946684800000,946684799960,25000.0,25001.0\n")
		for range mostQuotes/line + 3 {
			q.quote(25000)
		}
		if did, waiting := q.figures(); did.dropped != 3 || waiting != mostQuotes/line*line {
			t.Errorf("%d dropped, %d bytes wait", did.dropped, waiting)
		}
		if err := os.MkdirAll(q.day(newYear)+".part", 0o755); err != nil {
			t.Fatal(err)
		}
		late := q.taken()
		q.quote(25000)
		q.settle(written{failed: late, err: syscall.ENOSPC})
		if did, waiting := q.figures(); did.dropped != 3+mostQuotes/line || waiting != line {
			t.Errorf("%d dropped, %d bytes wait once they could not be written", did.dropped, waiting)
		}
	})
}

func TestTheFilesOfOldDaysGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := filesOf(t, t.TempDir(), 30)
		bars := filepath.Join(q.prices, "capital/bars/us100/1999-11-30.csv.gz")
		for _, file := range []string{bars, q.day("1999-12-01"), q.day("1999-12-02"), q.day("notes")} {
			if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, nil, 0o644)); err != nil {
				t.Fatal(err)
			}
		}
		q.write()
		if _, err := os.Stat(q.day("1999-12-01")); err == nil {
			t.Error("a day of 31 days ago is still there")
		}
		for _, file := range []string{bars, q.day("1999-12-02"), q.day("notes")} {
			if _, err := os.Stat(file); err != nil {
				t.Error(err)
			}
		}
		if !strings.Contains(q.lines.String(), "Retention of 30 day(s) of quote files: 1 removed.") {
			t.Error(q.lines.String())
		}
		q.close()
	})
}

func TestASecondFeedWritesNoQuote(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder := t.TempDir()
		first, second := filesOf(t, folder, 0), filesOf(t, folder, 0)
		first.quote(1)
		first.write()
		second.quote(2)
		second.write()
		second.quote(2)
		second.write()
		if did, waiting := second.figures(); !did.lockedOut || did.dropped != 2 || waiting != 0 || strings.Count(second.lines.String(), "Another feed holds the lock") != 1 {
			t.Errorf("%+v, %d bytes wait, said %s", did, waiting, second.lines.String())
		}
		first.close()
		second.quote(3)
		second.write()
		second.close()
		if did, _ := second.figures(); did.lockedOut {
			t.Error("the files are free, and it says that they are not")
		}
		if held := first.holds(first.day(newYear) + ".part"); held != quoteColumns+"946684800000,946684799960,1.0,2.0\n946684800000,946684799960,3.0,4.0\n" {
			t.Errorf("it holds %q", held)
		}
	})
}
