package shadow

import (
	"bytes"
	"context"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pytime"
)

// The scheduler says in its log each thing it sends: what the live one's log says it sent and what the shadow's says it
// would have sent are set side by side, their moments left out.

// follower reads the lines written to a file from now on.
type follower struct {
	path string
	read int64
	last string
}

func follow(path string) *follower {
	f := &follower{path: path}
	if there, err := os.Stat(path); err == nil {
		f.read = there.Size()
	}
	return f
}

// lines gives the whole lines written since the last call, none twice in a row: a service of Python's writes each twice.
func (f *follower) lines() []string {
	file, err := os.Open(f.path)
	if err != nil {
		return nil
	}
	defer file.Close()
	if there, err := file.Stat(); err == nil && there.Size() < f.read {
		f.read = 0 // the file was begun again
	}
	content, err := io.ReadAll(io.NewSectionReader(file, f.read, 1<<24))
	if err != nil {
		return nil
	}
	whole := content[:bytes.LastIndexByte(content, '\n')+1]
	f.read += int64(len(whole))
	var found []string
	for line := range strings.Lines(string(whole)) {
		if line != f.last {
			found = append(found, strings.TrimRight(line, "\n"))
		}
		f.last = line
	}
	return found
}

var (
	sent     = regexp.MustCompile(` - (?:INFO|ERROR) - root - (Send message to channel .*|Sent internal signal to web_server: .*|Failed to send internal signal to web_server: .*|Not sent to the web server .*)$`)
	momentOf = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(\.\d+)?Z?`)
)

// Sends compares what two schedulers say they sent.
type Sends struct {
	Live, Shadow string // their log files
	Compared     func(ctx context.Context, what string, same bool, live, shadow, not string)

	waiting [2][]waiting
}

type waiting struct {
	what  string
	since time.Time
}

// aloneFor is how long one of the two may have sent what the other has not yet.
const aloneFor = 5 * time.Minute

// Run follows the two logs until ctx ends.
func (s *Sends) Run(ctx context.Context) {
	sides := [2]*follower{follow(s.Live), follow(s.Shadow)}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ended := false; !ended; {
		select {
		case <-ctx.Done():
			ended = true
		case <-tick.C:
		}
		now, keeping := pytime.Now(), context.WithoutCancel(ctx)
		for side, f := range sides {
			for _, line := range f.lines() {
				if found := sent.FindStringSubmatch(line); found != nil {
					what := momentOf.ReplaceAllString(found[1], "<then>")
					other := &s.waiting[1-side]
					if at := slices.IndexFunc(*other, func(w waiting) bool { return w.what == what }); at >= 0 {
						*other = slices.Delete(*other, at, at+1)
						s.Compared(keeping, what, true, what, what, "")
						continue
					}
					s.waiting[side] = append(s.waiting[side], waiting{what, now})
				}
			}
		}
		for side := range s.waiting {
			s.waiting[side] = slices.DeleteFunc(s.waiting[side], func(w waiting) bool {
				switch {
				case now.Sub(w.since) >= aloneFor && side == 0:
					s.Compared(keeping, "sent", false, w.what, "nothing", "")
				case now.Sub(w.since) >= aloneFor:
					s.Compared(keeping, "sent", false, "nothing", w.what, "")
				case ended:
					s.Compared(keeping, "sent", false, "", "", "the shadow was stopped within five minutes of it")
				default:
					return false
				}
				return true
			})
		}
	}
}
