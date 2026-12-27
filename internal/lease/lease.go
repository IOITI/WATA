// Package lease says to the programs of a server whether it is theirs to act.
//
// WATA may run on several servers, of which one at a time leads: it alone trades, logs in to Saxo and speaks to the operator.
// Which one is settled outside the containers, by watacluster on each server. It writes here, in a folder that they all read,
// that its server leads and until when, and writes it again well before that. When it cannot, the lead ends by itself; the
// other servers wait for longer than that before one of them takes it.
//
// A server that is alone has neither the variable nor the file, and nothing here ever holds it back: its Lead is nil.
package lease

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/pause"
)

const (
	// Folder is where the file is, in memory: a server that starts again finds none.
	Folder = "/run/wata"
	file   = "lease.json"

	// Variable says that a server is one of several, whatever is in the folder: without a file its programs then wait. It is
	// written beside the releases of the containers, which every command that makes one reads.
	Variable = "WATA_CLUSTER"
	// elsewhere is a test's folder.
	elsewhere = "WATA_LEASE_DIR"

	// lookedEvery is how often the file is looked at, before the lead and during it.
	lookedEvery = 200 * time.Millisecond
)

// State is what the file says.
type State struct {
	Server string        `json:"server"`           // this one
	Leader string        `json:"leader,omitempty"` // the one that leads, "" while nobody is known to
	Term   int64         `json:"term"`             // which of the leads there have been
	Leads  bool          `json:"leads"`            // this server does
	Until  time.Duration `json:"until,omitempty"`  // it does no more from then on, by the machine's clock (Clock)
	Boot   string        `json:"boot"`             // the start of the machine that this clock counts from
	Config string        `json:"config,omitempty"` // the digest of config.json as it is now (Digest)
}

// Write puts a state in a folder, whole or not at all. The server's one agent does it.
func Write(folder string, s State) error {
	text, err := json.Marshal(s)
	if err != nil {
		return err
	}
	partial := filepath.Join(folder, "."+file+".part")
	if err := os.WriteFile(partial, text, 0o644); err != nil { //nolint:gosec // read by every container
		return err
	}
	return os.Rename(partial, filepath.Join(folder, file))
}

// Read gives the state in a folder.
func Read(folder string) (s State, err error) {
	text, err := os.ReadFile(filepath.Join(folder, file))
	if err != nil {
		return State{}, err
	}
	if err := json.Unmarshal(text, &s); err != nil {
		return State{}, fmt.Errorf("%s cannot be read: %w", filepath.Join(folder, file), err)
	}
	return s, nil
}

// Forget takes away what a folder says, for a server that is alone again. The agent that wrote it must have ended.
func Forget(folder string) error {
	if err := os.Remove(filepath.Join(folder, file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ErrLost is what every reason not to act is.
var ErrLost = errors.New("this server does not lead")

// lost is a reason not to act, in a whole sentence.
type lost struct{ words string }

func (l *lost) Error() string        { return l.words }
func (l *lost) Kind() string         { return "NotLeadingException" }
func (l *lost) Is(target error) bool { return target == ErrLost }

// clocks are the machine's: a test has its own.
type clocks struct {
	now  func() (time.Duration, error)
	boot func() (string, error)
}

// Lead is the right of this server to act, for one term. That of a server that is alone is nil, and never ends.
type Lead struct {
	folder string
	term   int64
	clocks clocks
}

// Term is which of the leads there have been this one is, 0 for a server that is alone.
func (l *Lead) Term() int64 {
	if l == nil {
		return 0
	}
	return l.term
}

// Err says why this server may not act now, nil while it may. The file is read each time: what it said a moment ago is
// worth nothing.
func (l *Lead) Err() error {
	if l == nil {
		return nil
	}
	s, err := l.clocks.state(l.folder)
	if err != nil {
		return err
	}
	if s.Term != l.term {
		return &lost{fmt.Sprintf("This server leads anew, under term %d: what began under term %d is over.", s.Term, l.term)}
	}
	return nil
}

// Watch comes back once the lead has ended, with the reason, or with nil once ctx has.
func (l *Lead) Watch(ctx context.Context) error {
	if l == nil {
		<-ctx.Done()
		return nil
	}
	for pause.For(ctx, lookedEvery) == nil {
		if err := l.Err(); err != nil {
			return err
		}
	}
	return nil
}

// state is what the folder says while it says that this server leads, and otherwise the reason it does not.
func (c clocks) state(folder string) (State, error) {
	s, err := Read(folder)
	if err != nil {
		return s, &lost{fmt.Sprintf("Nothing says that this server leads: %s.", err)}
	}
	if !s.Leads {
		if s.Leader == "" || s.Leader == s.Server {
			return s, &lost{"No server is known to lead."}
		}
		return s, &lost{fmt.Sprintf("%s leads, not this server (%s).", s.Leader, s.Server)}
	}
	boot, err := c.boot()
	if err != nil {
		return s, &lost{fmt.Sprintf("Nothing says when this machine started: %s.", err)}
	}
	if s.Boot != boot {
		return s, &lost{"The lead of this server was that of before the machine started again."}
	}
	now, err := c.now()
	if err != nil {
		return s, &lost{fmt.Sprintf("The machine's clock cannot be read: %s.", err)}
	}
	if over := now - s.Until; over >= 0 {
		return s, &lost{fmt.Sprintf("The lead of this server ended %.1f s ago: nothing renewed it.", over.Seconds())}
	}
	return s, nil
}

// Now gives the state in a folder, and why this server may not act if it may not.
func Now(folder string) (State, error) { return clocks{now: Clock, boot: Boot}.state(folder) }

type inContext struct{}

// With is a context that carries a program's lead, that of a server that is alone too.
func With(ctx context.Context, l *Lead) context.Context {
	return context.WithValue(ctx, inContext{}, l)
}

// Of is the lead that a context carries. What never stood at the gate, a command that the operator runs, is given the one its
// server has now, nil when it is alone; or the reason why it has none.
func Of(ctx context.Context) (*Lead, error) {
	if l, is := ctx.Value(inContext{}).(*Lead); is {
		return l, nil
	}
	in, c := folder(), clocks{now: Clock, boot: Boot}
	if alone(in) {
		return nil, nil
	}
	s, err := c.state(in)
	if err != nil {
		return nil, err
	}
	return &Lead{folder: in, term: s.Term, clocks: c}, nil
}

func folder() string { return cmp.Or(os.Getenv(elsewhere), Folder) }

// alone says whether this server is the only one: nothing says otherwise. A folder that cannot be looked at says nothing.
func alone(folder string) bool {
	if os.Getenv(Variable) != "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(folder, file))
	return errors.Is(err, fs.ErrNotExist)
}
