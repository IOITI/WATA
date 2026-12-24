package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// longestLine is the most bytes the runner may write in one line: a load answers with every alert of the history.
	longestLine = 64 << 20
	// toEnd is how long it has to end by itself once it is told nothing more, and lastWords how long what it wrote as it
	// ended is waited for.
	toEnd, lastWords = 2 * time.Second, time.Second
)

// child is the runner while it runs. One request at a time speaks to it.
type child struct {
	cmd   *exec.Cmd
	in    *os.File // what it is told
	out   *os.File // what it answers
	lines *bufio.Reader
	said  complaints
	ended chan struct{} // closed once it has ended, and all it complained of is read
}

// begin starts it in the folder of its program, with no environment. It is killed when ctx ends.
func begin(ctx context.Context, command []string, log *slog.Logger) (*child, error) {
	toRead, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer toRead.Close()
	out, toWrite, err := os.Pipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	defer toWrite.Close()
	c := &child{in: in, out: out, lines: bufio.NewReaderSize(out, 1<<16), said: complaints{log: log}, ended: make(chan struct{})}
	c.cmd = exec.CommandContext(ctx, command[0], command[1:]...)
	c.cmd.Dir = filepath.Dir(command[len(command)-1])
	c.cmd.Env = []string{} // none at all: nil would be this program's
	c.cmd.Stdin, c.cmd.Stdout, c.cmd.Stderr = toRead, toWrite, &c.said
	c.cmd.WaitDelay = lastWords
	if err := c.cmd.Start(); err != nil {
		c.close()
		return nil, err
	}
	go func() {
		defer close(c.ended)
		_ = c.cmd.Wait() // how it ended is read in its state
		c.said.end()
	}()
	return c, nil
}

func (c *child) close() {
	c.in.Close()
	c.out.Close()
}

func (c *child) over() bool {
	select {
	case <-c.ended:
		return true
	default:
		return false
	}
}

// leave lets go at once of whoever waits for it, to be read or to answer. It is only good to be stopped then.
func (c *child) leave() {
	_ = c.in.SetWriteDeadline(time.Unix(1, 0))
	_ = c.out.SetReadDeadline(time.Unix(1, 0))
}

// stop tells it nothing more: it ends by itself, unless a script keeps it busy, and is killed then.
func (c *child) stop(patience time.Duration) {
	c.in.Close()
	select {
	case <-c.ended:
		c.close()
	case <-time.After(patience):
		c.kill()
	}
}

func (c *child) kill() {
	_ = c.cmd.Process.Kill()
	<-c.ended
	c.close()
}

// tell writes it one message, a line.
func (c *child) tell(message *pyjson.Object) error {
	line, err := pyjson.Marshal(message, inLine)
	if err != nil {
		return unreadable("ValueError")
	}
	if _, err := c.in.Write(append(line, '\n')); err != nil {
		return errSilent
	}
	return nil
}

// hear reads its next message, a line. It is good until the next one is heard.
func (c *child) hear() (*pyjson.Object, error) {
	line, err := c.lines.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		whole := bytes.Clone(line)
		for errors.Is(err, bufio.ErrBufferFull) {
			line, err = c.lines.ReadSlice('\n')
			if whole = append(whole, line...); len(whole) > longestLine+1 {
				return nil, unreadable("ValueError")
			}
		}
		line = whole
	}
	if err != nil && len(line) == 0 {
		return nil, errSilent
	}
	value, err := pyjson.Unmarshal(line)
	if err != nil {
		return nil, unreadable(kindOf(err))
	}
	message, is := value.(*pyjson.Object)
	if !is {
		return nil, unreadable("ValueError")
	}
	return message, nil
}

// exchange tells it a request and hears its answer, what it asks for given meanwhile.
func (c *child) exchange(ctx context.Context, request *pyjson.Object, id int64, series Series) (*pyjson.Object, error) {
	err := c.tell(request)
	for err == nil {
		var heard *pyjson.Object
		if heard, err = c.hear(); err != nil {
			break
		}
		if heard.Has("ask") {
			err = c.tell(answered(ctx, heard, series))
			continue
		}
		if !pyjson.Equal(heard.Get("id"), id) {
			return nil, unreadable("ValueError")
		}
		if !pyjson.Truthy(heard.Get("ok")) {
			return nil, refusal(heard.Get("error"))
		}
		return heard, nil
	}
	if !errors.Is(err, errSilent) {
		return nil, err
	}
	// Neither read nor heard any more, it has ended or is about to.
	select {
	case <-c.ended:
		code := process.ExitOf(c.cmd.ProcessState)
		return nil, &Down{fmt.Sprintf("The Pine runner ended (exit code %d): %s%s", int(code), code.Said(), c.said.last())}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// errSilent is a runner that reads no more, or says no more.
var errSilent = errors.New("the runner hears or says nothing more")

func unreadable(kind string) error { return &Down{"The Pine runner could not be read: " + kind} }

func kindOf(err error) string {
	if syntax := (*pyjson.SyntaxError)(nil); errors.As(err, &syntax) {
		return "JSONDecodeError"
	}
	return "UnicodeDecodeError"
}

const (
	// longestComplaint are the characters logged of a line, and mostKept the bytes kept of one: more than those hold.
	longestComplaint, mostKept = 500, 1 << 12
	lastComplaints             = 3
)

// complaints are what the runner writes on its standard error. Each line is logged; the last ones are said when it ends:
// Node says there that its heap is full.
type complaints struct {
	log   *slog.Logger
	line  []byte // the one being written
	begun bool
	lines []string // the last ones
}

func (s *complaints) Write(text []byte) (int, error) {
	written := len(text)
	for len(text) > 0 {
		line, rest, whole := bytes.Cut(text, []byte("\n"))
		s.begun = true
		s.line = append(s.line, line[:min(len(line), mostKept-len(s.line))]...)
		if whole {
			s.end()
		}
		text = rest
	}
	return written, nil
}

// end is the end of the line being written, if there is one.
func (s *complaints) end() {
	if !s.begun {
		return
	}
	text := pytext.Head(strings.TrimRightFunc(pytext.Decode(s.line), pytext.IsSpace), longestComplaint)
	s.line, s.begun = s.line[:0], false
	if text != "" {
		s.lines = append(s.lines[max(0, len(s.lines)-lastComplaints+1):], text)
	}
	s.log.Warn("Pine runner: " + text)
}

// last is what it said last, to follow how it ended.
func (s *complaints) last() string {
	if len(s.lines) == 0 {
		return ""
	}
	return ". It said: " + strings.Join(s.lines, " | ")
}
