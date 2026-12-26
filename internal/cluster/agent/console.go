package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
)

// What the agent does for WATA's console, whose container alone has a folder of sockets in common with it: it answers its
// questions, of a fixed list, and leads the console of a server that waits to the one of the server that leads.
//
//	agent/agent.sock    the agent's own, which the container only reads: the console's questions
//	agent/leader.sock   the agent's own too: whatever is said to it is said to the leader's console
//	own/admin.sock      the console's, where it answers what comes from the other servers
const (
	consoleAgent  = "agent/agent.sock"
	consoleLeader = "agent/leader.sock"
	consoleOwn    = "own/admin.sock"
)

// ofTheConsole are the orders that it may ask for: those of the operator's commands which concern the whole cluster.
var ofTheConsole = []string{"/state", "/invite", "/let-in", "/turn-away", "/give", "/lead", "/hold", "/remove", "/start"}

// listensIn opens a socket in the console's folder, nil where the server has no console.
func listensIn(ctx context.Context, folder, name string) (net.Listener, error) {
	at := filepath.Join(folder, name)
	if folder == "" {
		return nil, nil
	}
	if _, err := os.Stat(filepath.Dir(at)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	socket, err := new(net.ListenConfig).Listen(ctx, "unix", at)
	if err != nil {
		return nil, err
	}
	return socket, os.Chmod(at, 0o600)
}

// answersIn has a handler answer at a socket of the console's until ctx ends.
func answersIn(ctx context.Context, folder string, handler http.Handler) error {
	socket, err := listensIn(ctx, folder, consoleAgent)
	if socket == nil || err != nil {
		return err
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(ofTheConsole, r.URL.Path) && r.URL.Path != "/create" {
			refuse(w, http.StatusNotFound, errors.New("The console may not ask for this."))
			return
		}
		handler.ServeHTTP(w, r)
	}), ReadHeaderTimeout: askWithin}
	context.AfterFunc(ctx, func() { _ = server.Close() })
	go func() { _ = server.Serve(socket) }()
	return nil
}

// forTheConsole opens what the console of this server is given.
func (a *Agent) forTheConsole(ctx context.Context) error {
	if err := answersIn(ctx, a.Console, a.orders()); err != nil {
		return err
	}
	ways, err := listensIn(ctx, a.Console, consoleLeader)
	if err != nil {
		return err
	}
	if ways != nil {
		context.AfterFunc(ctx, func() { _ = ways.Close() })
		go relays(ctx, ways, a.leadersConsole)
	}
	go relays(ctx, a.port.On(link.Pages), a.ownConsole)
	return nil
}

func relays(ctx context.Context, from net.Listener, to func(context.Context) (net.Conn, error)) {
	for {
		c, err := from.Accept()
		if err != nil {
			return
		}
		go func() {
			limited, end := context.WithTimeout(ctx, askWithin)
			far, err := to(limited)
			end()
			if err != nil {
				_ = c.Close()
				return
			}
			replica.Splice(ctx, c, far)
		}()
	}
}

func (a *Agent) leadersConsole(ctx context.Context) (net.Conn, error) {
	m, is := a.named(a.known.Load().leader)
	if !is || m.Name == a.settings.Name {
		return nil, errors.New("No other server leads.")
	}
	return link.Dial(ctx, a.key, m.Address, m.Key, link.Pages)
}

func (a *Agent) ownConsole(ctx context.Context) (net.Conn, error) {
	if a.Console == "" || !a.leading.Load() {
		return nil, errors.New("This server does not lead.")
	}
	return replica.Socket(ctx, filepath.Join(a.Console, consoleOwn))
}

// Beginning is how far a server is in coming to its place in a cluster, when it was asked from the console.
type Beginning struct {
	Lines []string  `json:"lines"` // what was said, the last ones
	Error string    `json:"error,omitempty"`
	Done  bool      `json:"done"`
	At    time.Time `json:"at"`
}

const linesKept = 12

// begins runs that beginning, one at a time, and remembers what it says.
type begins struct {
	mu   sync.Mutex
	runs bool
	now  *Beginning
	do   func(ctx context.Context, force bool) error
}

func (b *begins) Write(text []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for line := range strings.Lines(string(text)) {
		if line = strings.TrimSpace(line); line != "" {
			b.now.Lines = append(b.now.Lines, line)
		}
	}
	b.now.Lines = slices.Clone(b.now.Lines[max(0, len(b.now.Lines)-linesKept):])
	b.now.At = time.Now().UTC()
	return len(text), nil
}

func (b *begins) said() *Beginning {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.now == nil {
		return nil
	}
	now := *b.now
	return &now
}

// start is given the agent's own time: it goes on once who asked for it was answered.
func (b *begins) start(ctx context.Context, force bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.runs {
		return errors.New("It is under way already.")
	}
	b.runs, b.now = true, &Beginning{Lines: []string{}, At: time.Now().UTC()}
	go func() {
		err := b.do(ctx, force)
		b.mu.Lock()
		defer b.mu.Unlock()
		b.runs, b.now.Done, b.now.At = false, err == nil, time.Now().UTC()
		if err != nil {
			b.now.Error = err.Error()
		}
	}()
	return nil
}

// alone is what an agent answers on a server that is in no cluster: that it is, and how one is set up.
type alone struct {
	Alone     bool       `json:"alone"`
	Release   string     `json:"release"`
	Beginning *Beginning `json:"beginning,omitempty"`
}

type creating struct {
	Name    string      `json:"name"`
	Address string      `json:"address"`
	VoteBy  VoteBy      `json:"vote_by"`
	Place   *vote.Place `json:"place"`
}

// idles waits on a server that is alone until a cluster is set up on it, from the console or by a command.
func (p places) idles(ctx context.Context, release string, b *begins) error {
	idle, end := context.WithCancel(ctx)
	defer end()
	var one sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("POST /state", func(w http.ResponseWriter, _ *http.Request) { reply(w, alone{true, release, b.said()}) })
	mux.HandleFunc("POST /create", func(w http.ResponseWriter, r *http.Request) {
		var asked creating
		if !read(w, r, &asked) {
			return
		}
		one.Lock()
		defer one.Unlock()
		limited, cancel := context.WithTimeout(r.Context(), changeWithin)
		defer cancel()
		s := Settings{Name: asked.Name, Address: withPort(asked.Address), Listen: cmp.Or(p.listen, ":"+strconv.Itoa(Port)), VoteBy: asked.VoteBy}
		if s.VoteBy == ByBucket {
			s.Place = asked.Place
		}
		if err := Creates(limited, p.folder, s); err != nil {
			answer(w, nil, err)
			return
		}
		answer(w, nil, b.start(ctx, false))
		time.AfterFunc(200*time.Millisecond, end) // once this is answered, the agent of the cluster takes over
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { refuse(w, http.StatusConflict, ErrNoCluster) })
	if err := answersIn(idle, p.console, mux); err != nil {
		return fmt.Errorf("The console cannot be answered: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-idle.Done():
			return nil
		case <-time.After(p.lookEvery):
			if _, err := Load(p.folder); !errors.Is(err, ErrNoCluster) {
				return nil // watacluster create, or join
			}
		}
	}
}

// Machine is a server as its system sees it.
type Machine struct {
	DiskFree   int         `json:"disk_free_percent"`
	MemoryFree int         `json:"memory_free_percent,omitempty"`
	Containers []Container `json:"containers"`
}

// Container is one of the server's, running or not.
type Container struct {
	Name    string `json:"name"`
	State   string `json:"state"`   // Docker's word: running, exited, restarting…
	Release string `json:"release"` // of its image
	Since   string `json:"since"`   // in Docker's words: "Up 3 hours"
}

// Own is what a server says of itself to the others.
type Own struct {
	At      time.Time        `json:"at"`
	Online  bool             `json:"online"`
	Saxo    bool             `json:"saxo"`
	Refusal string           `json:"refusal,omitempty"` // why it would not take over were the leader to end now
	Vote    Vote             `json:"vote"`
	Files   map[string]Files `json:"files,omitempty"`
	Doing   string           `json:"doing,omitempty"`
	Silent  bool             `json:"silent,omitempty"`
	Machine *Machine         `json:"machine,omitempty"`
}

func (a *Agent) own() *Own {
	last := a.lately.Load()
	if last == nil {
		return nil
	}
	now := *last
	now.At, now.Machine = time.Now().UTC(), a.machine.Load()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.known.Load().leader != a.settings.Name && len(a.files) > 0 {
		now.Files = map[string]Files{}
		for name, one := range a.files {
			now.Files[name] = one
		}
	}
	return &now
}

func (a *Agent) ownNow() *Own {
	s := &a.state
	return &Own{Online: s.Online, Saxo: s.Saxo, Vote: s.Vote, Doing: s.Database.Doing, Silent: s.Database.Silent}
}
