package agent

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// State is the cluster as this server sees it.
type State struct {
	At       time.Time          `json:"at"`
	Server   string             `json:"server"`
	Release  string             `json:"release"`
	VoteOnly bool               `json:"vote_only,omitempty"`
	Leads    bool               `json:"leads"` // its programs may act
	Online   bool               `json:"online"`
	Leader   string             `json:"leader,omitempty"`
	Term     int64              `json:"term,omitempty"`
	Ready    string             `json:"ready,omitempty"`
	Hold     bool               `json:"hold,omitempty"`
	Refusal  string             `json:"refusal,omitempty"` // why this server would not take the lead by itself now
	Vote     Vote               `json:"vote"`
	Members  []cluster.Member   `json:"members"`
	Reached  map[string]Reached `json:"reached,omitempty"`
	History  []cluster.Change   `json:"history,omitempty"`
	Coming   *Coming            `json:"coming,omitempty"`
	Database Base               `json:"database"`
	Saxo     bool               `json:"saxo"` // it is reached
	Files    map[string]Files   `json:"files,omitempty"`
	Machine  *Machine           `json:"machine,omitempty"`
	// Beginning is how far it is in coming to its place, when the console asked for it.
	Beginning *Beginning `json:"beginning,omitempty"`
}

// Base is this server's database.
type Base struct {
	Primary bool             `json:"primary"` // written to, and no copy
	Silent  bool             `json:"silent,omitempty"`
	Behind  map[string]int64 `json:"behind,omitempty"` // to the leader, the copies: how many bytes each lacks
	Doing   string           `json:"doing,omitempty"`
}

// Vote is how the vote went last.
type Vote struct {
	By           VoteBy    `json:"by"`
	At           time.Time `json:"at,omitzero"` // the last one that was answered
	Milliseconds int64     `json:"milliseconds"`
	Error        string    `json:"error,omitempty"`
	Voters       int       `json:"voters,omitempty"` // the servers that have a vote, where they vote
}

// Reached is another server, as last asked.
type Reached struct {
	At           time.Time `json:"at,omitzero"` // the last time it answered
	Milliseconds int64     `json:"milliseconds"`
	Release      string    `json:"release,omitempty"`
	Saxo         bool      `json:"saxo,omitempty"` // it reaches Saxo
	Error        string    `json:"error,omitempty"`
	Ahead        int64     `json:"ahead_milliseconds"` // its clock, of this server's
	Own          *Own      `json:"own,omitempty"`      // what it said of itself
}

// standing keeps what the loop knows for those who ask.
func (a *Agent) standing(s cluster.Sight, o cluster.Orders, c replica.Copies) {
	a.state.Database, a.state.Saxo = Base{Primary: c.Primary, Silent: c.Silent, Behind: c.Behind, Doing: c.Doing}, a.saxo.Load()
	a.state.At, a.state.Server, a.state.Release, a.state.Leads, a.state.Online = time.Now().UTC(), a.settings.Name, a.Release, o.Leads, s.Online
	a.state.Vote.By, a.state.Refusal = a.settings.VoteBy, a.rules.Refusal(s)
	if a.state.Vote.Voters = 0; o.Leads {
		a.state.Vote.Voters = int(a.voters.Load())
	}
	a.documented()
	own := a.ownNow()
	own.Refusal = a.rules.Unfit(s)
	a.lately.Store(own)
}

func (a *Agent) documented() {
	if d := a.rules.Seen(); d != nil {
		a.state.Leader, a.state.Term, a.state.Ready, a.state.Hold, a.state.Members, a.state.History = d.Leader, d.Term, d.Ready, d.Hold, d.Members, d.History
	}
}

// State is what this server knows now.
func (a *Agent) State(ctx context.Context) (s State, err error) {
	if err := a.inLoop(ctx, func() { a.documented(); s = a.state }); err != nil {
		return s, err
	}
	s.Members, s.History, s.Reached, s.Coming = slices.Clone(s.Members), slices.Clone(s.History), map[string]Reached{}, a.door.waiting()
	s.Machine = a.machine.Load()
	if a.Begins != nil {
		s.Beginning = a.Begins.said()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.known.Load().leader != a.settings.Name {
		s.Files = maps.Clone(a.files)
	}
	for _, m := range s.Members {
		if known, is := a.reached[m.Name]; is {
			s.Reached[m.Name] = known
		}
	}
	return s, nil
}

// standsBy is all that a server that only votes has to do: know the other servers, which it can only be told.
func (a *Agent) standsBy(ctx context.Context) {
	a.state.At, a.state.Server, a.state.Release, a.state.VoteOnly, a.state.Online = time.Now().UTC(), a.settings.Name, a.Release, true, a.online.Load()
	a.state.Vote.By, a.state.Members = a.settings.VoteBy, a.known.Load().members
	_ = ctx
	a.lately.Store(a.ownNow())
}

// looks sees every few seconds whether the internet and the other servers are reached.
func (a *Agent) looks(ctx context.Context) {
	for {
		var each sync.WaitGroup
		each.Go(func() {
			seen := a.Outside(ctx)
			a.online.Store(seen.Internet)
			a.saxo.Store(seen.Saxo)
		})
		for _, m := range a.known.Load().members {
			if m.Name != a.settings.Name {
				each.Go(func() { a.look(ctx, m) })
			}
		}
		each.Wait()
		a.mendsVotes(ctx)
		if pause.For(ctx, min(lookedEvery, a.Timing.Lead/3)) != nil {
			return
		}
	}
}

// hello is what two agents say to each other: a server that only votes learns so who the others are.
type hello struct {
	Release string           `json:"release"`
	Saxo    bool             `json:"saxo"`
	Leader  string           `json:"leader,omitempty"` // as the vote gives it, with its term
	Term    int64            `json:"term,omitempty"`
	Serial  int64            `json:"serial"`
	Members []cluster.Member `json:"members"`
	Own     *Own             `json:"own,omitempty"`
}

func (a *Agent) says() hello {
	known := a.known.Load()
	return hello{Release: a.Release, Saxo: a.saxo.Load(), Leader: known.leader, Term: known.term, Serial: known.serial, Members: known.members, Own: a.own()}
}

func (a *Agent) look(ctx context.Context, m cluster.Member) {
	limited, end := context.WithTimeout(ctx, askWithin)
	defer end()
	began := time.Now()
	var said hello
	err := call(limited, a.client(m), "/hello", a.says(), &said)
	if err == nil {
		a.hears(ctx, m, said)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := a.reached[m.Name]
	took := time.Since(began)
	seen.Milliseconds, seen.Error = took.Milliseconds(), ""
	if err != nil {
		seen.Error = err.Error()
	} else {
		seen.At, seen.Release, seen.Saxo = time.Now().UTC(), said.Release, said.Saxo
		if seen.Own = said.Own; said.Own != nil {
			seen.Ahead = said.Own.At.Sub(began.Add(took / 2)).Milliseconds()
		}
	}
	a.reached[m.Name] = seen
}

// mendsVotes gives each server its vote once they are three, and takes away that of one that was removed. With two, the vote
// stays the first one's: were both needed, the end of either would leave the other without a vote.
func (a *Agent) mendsVotes(ctx context.Context) {
	if a.quorum == nil || !a.leading.Load() || !a.mends.Load() {
		return
	}
	voters, err := a.quorum.Voters()
	if err != nil {
		return
	}
	voting := 0
	for _, one := range voters {
		if !one.Listens {
			voting++
		}
	}
	a.voters.Store(int64(voting))
	members := slices.DeleteFunc(slices.Clone(a.known.Load().members), func(m cluster.Member) bool { return m.Lost })
	limited, end := context.WithTimeout(ctx, voteWithin)
	defer end()
	for _, one := range voters {
		if _, still := a.named(one.Name); !still {
			err = errors.Join(err, a.quorum.Remove(limited, one.Name))
		}
	}
	for _, m := range members {
		wanted := vote.Voter{Name: m.Name, Address: m.Address, Listens: len(members) < 3}
		full := wanted
		full.Listens = false
		if !slices.Contains(voters, wanted) && !slices.Contains(voters, full) {
			err = errors.Join(err, a.quorum.Add(limited, wanted))
		}
	}
	if err != nil {
		a.Log.Warn(fmt.Sprintf("The servers that vote could not all be settled, which is tried again: %s", err))
	}
}

// pass hands a vote to the server that orders them.
func (a *Agent) pass(ctx context.Context, address string, request []byte) ([]byte, error) {
	m, is := a.at(address)
	if !is {
		return nil, fmt.Errorf("No server of the cluster is at %s.", address)
	}
	var said []byte
	err := call(ctx, a.client(m), "/vote", request, &said)
	return said, err
}

// calls are what the other servers ask.
func (a *Agent) calls() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hello", func(w http.ResponseWriter, r *http.Request) {
		var said hello
		if !read(w, r, &said) {
			return
		}
		if m, is := a.named(link.From(r.Context()).Name); is {
			a.hears(r.Context(), m, said)
			if a.settings.VoteOnly {
				a.isTold(r.Context(), m.Name, said)
			}
		}
		reply(w, a.says())
	})
	mux.HandleFunc("POST /promise", func(w http.ResponseWriter, r *http.Request) {
		var asked promise
		if !read(w, r, &asked) {
			return
		}
		err := a.inLoop(r.Context(), func() {
			now, wrong := lease.Clock()
			asked.Given = wrong == nil && !a.settings.VoteOnly && a.rules.Asked(now, link.From(r.Context()).Name, asked.Term)
		})
		if err != nil {
			refuse(w, http.StatusServiceUnavailable, err)
			return
		}
		reply(w, asked)
	})
	if a.db != nil {
		a.sends(mux)
	}
	mux.HandleFunc("POST /received", func(w http.ResponseWriter, r *http.Request) {
		if a.db == nil {
			refuse(w, http.StatusNotFound, errors.New("This server only votes."))
			return
		}
		text, err := a.db.Received(r.Context())
		if err != nil {
			refuse(w, http.StatusServiceUnavailable, err)
			return
		}
		reply(w, text)
	})
	mux.HandleFunc("POST /give", func(w http.ResponseWriter, r *http.Request) {
		answer(w, nil, a.gives(r.Context(), link.From(r.Context()).Name)) // to the server that asks, and to no other
	})
	mux.HandleFunc("POST /vote", func(w http.ResponseWriter, r *http.Request) {
		var asked []byte
		if a.quorum == nil {
			refuse(w, http.StatusNotFound, errors.New("The servers of this cluster do not vote: a bucket holds the vote."))
		} else if read(w, r, &asked) {
			ctx, end := context.WithTimeout(r.Context(), voteWithin)
			defer end()
			reply(w, a.quorum.Answer(ctx, asked))
		}
	})
	return mux
}

// isTold takes from a server that holds WATA's data who is in the cluster: one that only votes cannot read the document.
func (a *Agent) isTold(ctx context.Context, from string, said hello) {
	m, is := a.named(from)
	if !is || m.VoteOnly || said.Serial <= a.known.Load().serial {
		return
	}
	if !slices.ContainsFunc(said.Members, func(one cluster.Member) bool { return one.Key == a.key.Print() }) {
		a.Log.Warn(fmt.Sprintf("%s says that this server is no longer of the cluster.", from))
		return
	}
	_ = a.inLoop(ctx, func() { a.learns(cluster.Document{Serial: said.Serial, Members: said.Members}) })
}

func (a *Agent) joins() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /join", a.joinRoute)
	return mux
}
