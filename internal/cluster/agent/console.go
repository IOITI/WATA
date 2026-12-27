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

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
)

// What the agent does for WATA's console, whose container alone has a folder of sockets in common with it: it answers its
// questions, of a fixed list, and leads the console of a server that waits to the one of the server that leads.
//
//	agent/agent.sock    the agent's own, which the container only reads: the console's questions
//	agent/leader.sock   the agent's own too: whatever is said to it is said to the leader's console
//	agent/ready.sock    the same, to the console of the server that is ready to take over, which runs backtests for the leader's
//	own/works.sock      the console's, where it is asked for them
//	own/admin.sock      the console's, where it answers what comes from the other servers
const (
	consoleAgent  = "agent/agent.sock"
	consoleLeader = "agent/leader.sock"
	consoleReady  = "agent/ready.sock"
	consoleOwn    = "own/admin.sock"
	consoleWorks  = "own/works.sock"
)

// ofTheConsole are the orders that it may ask for: those of the operator's commands which concern the whole cluster.
var ofTheConsole = []string{"/state", "/invite", "/let-in", "/turn-away", "/give", "/lead", "/hold", "/remove", "/start", "/copy"}

// listensIn opens a socket in the console's folder, nil where the server has no console.
func listensIn(ctx context.Context, folder, name string) (net.Listener, error) {
	at := filepath.Join(folder, name)
	if folder == "" {
		return nil, nil
	}
	if _, err := os.Stat(filepath.Dir(at)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return replica.Listen(ctx, at)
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
	for name, to := range map[string]relay{consoleLeader: a.leadersConsole, consoleReady: a.readysConsole} {
		ways, err := listensIn(ctx, a.Console, name)
		if err != nil {
			return err
		}
		if ways != nil {
			context.AfterFunc(ctx, func() { _ = ways.Close() })
			go relays(ctx, ways, to)
		}
	}
	go relays(ctx, a.port.On(link.Pages), a.ownConsole)
	go relays(ctx, a.port.On(link.Works), a.ownWorks)
	return nil
}

// relay opens where a connection is to lead.
type relay func(ctx context.Context, from net.Conn) (net.Conn, error)

func relays(ctx context.Context, from net.Listener, to relay) {
	for {
		c, err := from.Accept()
		if err != nil {
			return
		}
		go func() {
			limited, end := context.WithTimeout(ctx, askWithin)
			far, err := to(limited, c)
			end()
			if err != nil {
				_ = c.Close()
				return
			}
			replica.Splice(ctx, c, far)
		}()
	}
}

func (a *Agent) leadersConsole(ctx context.Context, _ net.Conn) (net.Conn, error) {
	m, is := a.named(a.known.Load().leader)
	if !is || m.Name == a.settings.Name {
		return nil, errors.New("No other server leads.")
	}
	return link.Dial(ctx, a.key, m.Address, m.Key, link.Pages)
}

func (a *Agent) readysConsole(ctx context.Context, _ net.Conn) (net.Conn, error) {
	m, is := a.named(a.known.Load().ready)
	if !is || !a.leading.Load() {
		return nil, errors.New("No other server is ready.")
	}
	return link.Dial(ctx, a.key, m.Address, m.Key, link.Works)
}

// ownWorks leads the console of the server that leads, and no other, to what this one does for it while it waits.
func (a *Agent) ownWorks(ctx context.Context, from net.Conn) (net.Conn, error) {
	known, is := from.(*link.Conn)
	if a.Console == "" || a.leading.Load() || !is || known.Name != a.known.Load().leader {
		return nil, errors.New("That server does not lead, or this one does.")
	}
	return replica.Socket(ctx, filepath.Join(a.Console, consoleWorks))
}

// ownConsole leads the console of a server that waits to this one's. It stands for the operator who signs in there: one that only
// votes, or was left behind, has none.
func (a *Agent) ownConsole(ctx context.Context, from net.Conn) (net.Conn, error) {
	if a.Console == "" || !a.leading.Load() {
		return nil, errors.New("This server does not lead.")
	}
	known, is := from.(*link.Conn)
	if !is || !a.holdsData(known.Name) {
		return nil, errors.New("That server has no console.")
	}
	return replica.Socket(ctx, filepath.Join(a.Console, consoleOwn))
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

// idles waits on a server that is alone until a cluster is set up on it, from the console or by a command.
func (p places) idles(ctx context.Context, release string, b *begins) error {
	idle, end := context.WithCancel(ctx)
	defer end()
	var one sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("POST /state", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, State{Alone: true, Release: release, At: time.Now().UTC(), Beginning: b.said()})
	})
	mux.HandleFunc("POST /create", func(w http.ResponseWriter, r *http.Request) {
		var asked cluster.Creating
		if !read(w, r, &asked) {
			return
		}
		one.Lock()
		defer one.Unlock()
		limited, cancel := context.WithTimeout(r.Context(), changeWithin)
		defer cancel()
		s := Settings{Name: asked.Name, Address: withPort(asked.Address), Listen: cmp.Or(p.listen, ":"+strconv.Itoa(Port)), VoteBy: asked.VoteBy}
		if s.VoteBy == ByBucket {
			s.Place = &vote.Place{Endpoint: asked.Endpoint, Region: asked.Region, Bucket: asked.Bucket, Folder: asked.Folder, KeyID: asked.KeyID, SecretKey: asked.SecretKey}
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
	return &Own{Leads: s.Leads, Online: s.Online, Saxo: s.Saxo, Vote: s.Vote, Doing: s.Database.Doing, Silent: s.Database.Silent}
}
