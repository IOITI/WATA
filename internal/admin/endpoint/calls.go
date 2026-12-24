package endpoint

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	logBytes     = 5 * 1024 * 1024
	logBackups   = 3
	keptCalls    = 200
	longArgument = 200 // characters past which an argument is written as its sum
)

// Calls is the log of what was asked of the tools: a line of JSON a call, and the last ones in memory for the System page.
type Calls struct {
	path string
	log  *slog.Logger

	mu      sync.Mutex
	recent  []*pyjson.Object
	failing bool
}

// NewCalls writes to path.
func NewCalls(path string, log *slog.Logger) *Calls { return &Calls{path: path, log: log} }

// Call is one call as the log keeps it.
type Call struct {
	Caller    any // the caller's name, nil for none
	Tool      string
	Arguments *pyjson.Object
	Outcome   string
	Took      time.Duration
	Detail    string
}

// Record writes it down.
func (c *Calls) Record(call Call) {
	arguments := pyjson.Obj()
	if call.Arguments != nil {
		for name, value := range call.Arguments.All() {
			arguments.Set(name, summarised(value))
		}
	}
	entry := pyjson.Obj("at", time.Now().UTC().Format(moment), "caller", call.Caller, "tool", call.Tool, "arguments", arguments,
		"outcome", call.Outcome, "milliseconds", call.Took.Milliseconds())
	if call.Detail != "" {
		entry.Set("detail", pytext.Head(call.Detail, 300))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recent = append(c.recent, entry)
	if len(c.recent) > keptCalls {
		c.recent = c.recent[len(c.recent)-keptCalls:]
	}
	line, err := pyjson.Marshal(entry, pyjson.Style{Unicode: true})
	if err == nil {
		err = c.write(append(line, '\n'))
	}
	if err == nil {
		c.failing = false
	} else if !c.failing { // said once: a full disk must not fill the console's own log with the same line
		c.failing = true
		c.log.Warn("Unable to write the MCP call log " + c.path + ": " + pytext.OSError(err))
	}
}

// summarised is an argument as the log keeps it: a long one by its size and its sum.
func summarised(value any) any {
	text, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	if err != nil {
		return "?"
	}
	if pytext.Len(string(text)) > longArgument {
		sum := sha256.Sum256(text)
		return pyjson.Obj("sha256", hex.EncodeToString(sum[:]), "chars", pytext.Len(string(text)))
	}
	return value
}

// Recent are the last calls, newest first.
func (c *Calls) Recent(most int) []*pyjson.Object {
	c.mu.Lock()
	defer c.mu.Unlock()
	last := slices.Clone(c.recent)
	slices.Reverse(last)
	return last[:min(most, len(last))]
}

func (c *Calls) write(line []byte) (err error) {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o777); err != nil {
		return err
	}
	if about, err := os.Stat(c.path); err == nil && about.Size() > 0 && about.Size()+int64(len(line)) > logBytes {
		if err := c.rotate(); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(c.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = file.Write(line)
	return err
}

func (c *Calls) rotate() error {
	older := func(number int) string {
		if number == 0 {
			return c.path
		}
		return c.path + "." + strconv.Itoa(number)
	}
	if err := os.Remove(older(logBackups)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for number := logBackups; number > 0; number-- {
		if err := os.Rename(older(number-1), older(number)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
