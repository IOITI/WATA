package vote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/raft"
	boltdb "github.com/hashicorp/raft-boltdb/v2"

	"github.com/IOITI/wata/internal/cluster"
)

// Quorum is a store that the servers hold themselves: a paper is replaced once most of them wrote it down (Raft). One of them
// orders the writes, which need not be the one that leads WATA; the others hand it what they ask.
type Quorum struct {
	name  string
	raft  *raft.Raft
	kept  *kept
	close func() error
	pass  func(ctx context.Context, address string, request []byte) ([]byte, error)
	knows atomic.Uint64 // the term of its order (Raft's) from which on this server knows of all that was voted before
}

// Seat is this server's place among those that vote.
type Seat struct {
	Name    string
	Address string // where the others reach it
	Folder  string // where it writes down what was voted: lost, the server must join again under a new name
	// Votes are the connections that the others open to vote, and Dial opens one to another server.
	Votes net.Listener
	Dial  func(ctx context.Context, address string) (net.Conn, error)
	// Pass hands a request to the server that orders the writes, whose Answer it brings back.
	Pass func(ctx context.Context, address string, request []byte) ([]byte, error)
	Log  io.Writer
}

// ballots are a seat's connections as Raft takes them.
type ballots struct {
	net.Listener
	seat  Seat
	taken context.Context //nolint:containedctx // until the seat is left: Raft asks for connections without one
}

// Addr is where the others reach this server, which they are told when it orders the writes: its port is open on all its
// addresses, and says none of them.
func (b ballots) Addr() net.Addr { return reached(b.seat.Address) }

type reached string

func (reached) Network() string  { return "tcp" }
func (r reached) String() string { return string(r) }

func (b ballots) Dial(address raft.ServerAddress, patience time.Duration) (net.Conn, error) {
	ctx, end := context.WithTimeout(b.taken, patience)
	defer end()
	c, err := b.seat.Dial(ctx, string(address))
	if err != nil {
		return nil, err
	}
	return ballot{c, context.AfterFunc(b.taken, func() { _ = c.Close() })}, nil
}

// ballot is a connection to another server, which ends with the seat: Raft ends only once what it asked is answered or given up,
// and a server that is off, or a link that is cut, answers nothing.
type ballot struct {
	net.Conn
	closed func() bool
}

func (b ballot) Close() error {
	b.closed()
	return b.Conn.Close()
}

// Voter is a server that votes, or that is only told what was voted.
type Voter struct {
	Name, Address string
	Listens       bool // it has no vote yet
}

const (
	summariesKept = 2 // summaries kept of what was voted
	summaryEvery  = 512
	transportWait = 10 * time.Second
	headStart     = 700 * time.Millisecond // of the server that orders the votes, before the others are asked to hand on the same
)

// Alone has a seat go on with itself alone, from what it knows: the others are lost for good, and must never vote again with
// what they know. It is done before Sit.
func Alone(s Seat) error {
	written, err := boltdb.New(boltdb.Options{Path: filepath.Join(s.Folder, "votes.db")})
	if err != nil {
		return fmt.Errorf("What was voted cannot be opened: %w", err)
	}
	defer written.Close()
	log := hclog.New(&hclog.LoggerOptions{Name: "vote", Output: s.Log, Level: hclog.Warn})
	summaries, err := raft.NewFileSnapshotStoreWithLogger(s.Folder, summariesKept, log)
	if err != nil {
		return err
	}
	_, transport := raft.NewInmemTransport(raft.ServerAddress(s.Address))
	settings := raft.DefaultConfig()
	settings.LocalID, settings.Logger = raft.ServerID(s.Name), log
	return raft.RecoverCluster(settings, &kept{}, written, written, summaries, transport,
		raft.Configuration{Servers: []raft.Server{{ID: raft.ServerID(s.Name), Address: raft.ServerAddress(s.Address)}}})
}

// Sit takes a server's seat. The first time, and on the first server alone, voters are those who begin.
func Sit(s Seat, voters ...Voter) (*Quorum, error) {
	if err := os.MkdirAll(s.Folder, 0o700); err != nil {
		return nil, err
	}
	written, err := boltdb.New(boltdb.Options{Path: filepath.Join(s.Folder, "votes.db")})
	if err != nil {
		return nil, fmt.Errorf("What was voted cannot be opened: %w", err)
	}
	log := hclog.New(&hclog.LoggerOptions{Name: "vote", Output: s.Log, Level: hclog.Warn})
	summaries, err := raft.NewFileSnapshotStoreWithLogger(s.Folder, summariesKept, log)
	if err != nil {
		_ = written.Close()
		return nil, err
	}
	taken, leave := context.WithCancel(context.Background())
	transport := raft.NewNetworkTransportWithConfig(&raft.NetworkTransportConfig{Stream: ballots{s.Votes, s, taken}, MaxPool: 2, Timeout: transportWait, Logger: log})
	settings := raft.DefaultConfig()
	settings.LocalID, settings.Logger = raft.ServerID(s.Name), log
	settings.SnapshotThreshold, settings.TrailingLogs = summaryEvery, summaryEvery
	settings.ShutdownOnRemove = false // one that loses its vote goes on listening
	if len(voters) > 0 {
		var first raft.Configuration
		for _, one := range voters {
			first.Servers = append(first.Servers, raft.Server{ID: raft.ServerID(one.Name), Address: raft.ServerAddress(one.Address)})
		}
		err = raft.BootstrapCluster(settings, written, written, summaries, transport, first)
		if errors.Is(err, raft.ErrCantBootstrap) {
			err = nil // it began before
		}
	}
	q := &Quorum{name: s.Name, kept: &kept{}, pass: s.Pass}
	if err == nil {
		q.raft, err = raft.NewRaft(settings, q.kept, written, written, summaries, transport)
	}
	if err != nil {
		leave()
		_ = transport.Close()
		_ = written.Close()
		return nil, fmt.Errorf("This server cannot take its seat among those that vote: %w", err)
	}
	q.close = sync.OnceValue(func() error {
		ends := q.raft.Shutdown()
		leave()
		return errors.Join(ends.Error(), transport.Close(), written.Close())
	})
	return q, nil
}

// Close leaves the seat, until it is taken again. Whatever is asked afterwards is refused.
func (q *Quorum) Close() error { return q.close() }

// request is what a server asks of the one that orders the writes.
type request struct {
	Do       string        `json:"do"` // read, replace, add, demote, remove
	Expected int64         `json:"expected,omitempty"`
	Paper    cluster.Paper `json:"paper,omitzero"`
	Voter    Voter         `json:"voter,omitzero"`
	Handed   bool          `json:"handed,omitempty"` // another handed it on: it goes no further
}

type answer struct {
	Paper cluster.Paper `json:"paper,omitzero"`
	Error string        `json:"error,omitempty"`
	Other bool          `json:"other,omitempty"` // another server may do what this one could not
}

// ErrNoMajority is a vote that cannot take place.
var ErrNoMajority = errors.New("Most of the servers that vote cannot be reached.")

func (q *Quorum) Read(ctx context.Context) (cluster.Paper, error) {
	paper, err := q.ask(ctx, request{Do: "read"})
	if err == nil && paper.Serial == 0 {
		return paper, ErrNone
	}
	return paper, err
}

func (q *Quorum) Replace(ctx context.Context, expected int64, paper cluster.Paper) (cluster.Paper, error) {
	if err := follows(expected, paper); err != nil {
		return cluster.Paper{}, err
	}
	return q.ask(ctx, request{Do: "replace", Expected: expected, Paper: paper})
}

// Add gives a server a vote, or has it listen.
func (q *Quorum) Add(ctx context.Context, v Voter) error {
	_, err := q.ask(ctx, request{Do: "add", Voter: v})
	return err
}

// Demote takes a server's vote away, and goes on telling it what is voted.
func (q *Quorum) Demote(ctx context.Context, name string) error {
	_, err := q.ask(ctx, request{Do: "demote", Voter: Voter{Name: name}})
	return err
}

// Remove takes a server out of those that vote or are told.
func (q *Quorum) Remove(ctx context.Context, name string) error {
	_, err := q.ask(ctx, request{Do: "remove", Voter: Voter{Name: name}})
	return err
}

// Voters are the servers that vote, as far as this one knows.
func (q *Quorum) Voters() (voters []Voter, err error) {
	known := q.raft.GetConfiguration()
	if err := known.Error(); err != nil {
		return nil, err
	}
	for _, one := range known.Configuration().Servers {
		voters = append(voters, Voter{Name: string(one.ID), Address: string(one.Address), Listens: one.Suffrage != raft.Voter})
	}
	return voters, nil
}

// ask has a request done by the server that orders the votes. Where the link to that one is broken, another server may still reach
// it: the others are asked to hand on the same. Done twice, none of the requests changes more than once.
func (q *Quorum) ask(ctx context.Context, r request) (cluster.Paper, error) {
	if q.raft.State() == raft.Leader {
		return q.do(ctx, r)
	}
	voters, err := q.Voters()
	if err != nil {
		return cluster.Paper{}, err
	}
	direct, name := q.raft.LeaderWithID()
	var others []string
	for _, one := range voters {
		if one.Name != q.name && one.Name != string(name) {
			others = append(others, one.Address)
		}
	}
	ctx, end := context.WithCancel(ctx)
	defer end()
	type came struct {
		from string
		answer
		err error
	}
	said, waited := make(chan came, 1+len(others)), 0
	asks := func(addresses ...string) {
		for _, address := range addresses {
			waited++
			go func() {
				a, err := q.hands(ctx, address, r)
				said <- came{address, a, err}
			}()
		}
	}
	late := time.NewTimer(headStart)
	defer late.Stop()
	wrong := ErrNoMajority
	if name != "" {
		asks(string(direct))
	} else {
		asks(others...)
		others = nil
	}
	for waited > 0 {
		select {
		case <-late.C:
		case one := <-said:
			waited--
			switch {
			case one.err == nil && one.Error == "":
				return one.Paper, nil
			case one.err == nil && !one.Other: // refused, and by the server that decides
				return cluster.Paper{}, errors.New(one.Error)
			case name != "" && one.from == string(direct) && one.err != nil:
				wrong = fmt.Errorf("The server that orders the votes does not answer: %w", one.err)
			}
		}
		asks(others...)
		others = nil
	}
	return cluster.Paper{}, wrong
}

// hands gives a request to another server, and brings its answer back.
func (q *Quorum) hands(ctx context.Context, address string, r request) (a answer, err error) {
	text, err := json.Marshal(r)
	if err != nil {
		return a, err
	}
	said, err := q.pass(ctx, address, text)
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(said, &a); err != nil {
		return a, fmt.Errorf("The answer cannot be read: %w", err)
	}
	return a, nil
}

// Answer does what another server asks, or hands it on, once, to the server that orders the votes.
func (q *Quorum) Answer(ctx context.Context, text []byte) []byte {
	var r request
	var a answer
	if err := json.Unmarshal(text, &r); err != nil {
		a.Error = "The request cannot be read."
	} else if q.raft.State() != raft.Leader {
		a = q.handsOn(ctx, r)
	} else if paper, err := q.do(ctx, r); err != nil {
		a.Error, a.Other = err.Error(), errors.Is(err, raft.ErrNotLeader)
	} else {
		a.Paper = paper
	}
	said, _ := json.Marshal(a)
	return said
}

func (q *Quorum) handsOn(ctx context.Context, r request) answer {
	address, name := q.raft.LeaderWithID()
	if r.Handed || name == "" {
		return answer{Error: "This server does not order the votes.", Other: true}
	}
	r.Handed = true
	a, err := q.hands(ctx, string(address), r)
	if err != nil {
		return answer{Error: err.Error(), Other: true}
	}
	return a
}

func (q *Quorum) do(ctx context.Context, r request) (cluster.Paper, error) {
	patience := transportWait
	if end, has := ctx.Deadline(); has {
		patience = max(time.Millisecond, time.Until(end))
	}
	var asked raft.Future
	order := q.raft.CurrentTerm()
	switch r.Do {
	case "read":
		if q.knows.Load() == order {
			asked = q.raft.VerifyLeader()
		} else { // just chosen to order the votes, it may not know yet that the last one before took place
			asked = q.raft.Barrier(patience)
		}
	case "replace":
		if err := follows(r.Expected, r.Paper); err != nil {
			return cluster.Paper{}, err
		}
		text, err := json.Marshal(r)
		if err != nil {
			return cluster.Paper{}, err
		}
		asked = q.raft.Apply(text, patience)
	case "add":
		add := q.raft.AddVoter
		if r.Voter.Listens {
			add = q.raft.AddNonvoter
		}
		asked = add(raft.ServerID(r.Voter.Name), raft.ServerAddress(r.Voter.Address), 0, patience)
	case "demote":
		asked = q.raft.DemoteVoter(raft.ServerID(r.Voter.Name), 0, patience)
	case "remove":
		asked = q.raft.RemoveServer(raft.ServerID(r.Voter.Name), 0, patience)
	default:
		return cluster.Paper{}, errors.New("The servers that vote do not know this request.")
	}
	done := make(chan error, 1)
	go func() { done <- asked.Error() }()
	select {
	case <-ctx.Done():
		return cluster.Paper{}, ctx.Err()
	case err := <-done:
		if err != nil {
			return cluster.Paper{}, fmt.Errorf("The vote did not take place: %w", err)
		}
	}
	if applied, is := asked.(raft.ApplyFuture); is && r.Do == "replace" {
		return applied.Response().(cluster.Paper), nil
	}
	if r.Do == "read" {
		q.knows.Store(order)
	}
	return q.kept.stands(), nil
}

// kept is the paper that was voted, the same on each server once it knows of the same votes.
type kept struct {
	mu    sync.Mutex
	paper cluster.Paper
}

func (k *kept) stands() cluster.Paper {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.paper
}

// Apply is given each vote in the one order that all the servers have.
func (k *kept) Apply(vote *raft.Log) any {
	var r request
	k.mu.Lock()
	defer k.mu.Unlock()
	if json.Unmarshal(vote.Data, &r) == nil && follows(r.Expected, r.Paper) == nil && r.Expected == k.paper.Serial {
		k.paper = r.Paper
	}
	return k.paper
}

func (k *kept) Snapshot() (raft.FSMSnapshot, error) { return summary{k.stands()}, nil }

func (k *kept) Restore(from io.ReadCloser) error {
	defer from.Close()
	var paper cluster.Paper
	if err := json.NewDecoder(from).Decode(&paper); err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.paper = paper
	return nil
}

type summary struct{ paper cluster.Paper }

func (s summary) Persist(to raft.SnapshotSink) error {
	if err := json.NewEncoder(to).Encode(s.paper); err != nil {
		_ = to.Cancel()
		return err
	}
	return to.Close()
}

func (summary) Release() {}
