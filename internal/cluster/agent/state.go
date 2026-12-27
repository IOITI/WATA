package agent

import (
	"cmp"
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
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// standing keeps what the loop knows for those who ask.
func (a *Agent) standing(s cluster.Sight, o cluster.Orders, c replica.Copies) {
	a.state.Database, a.state.Saxo = Base{Primary: c.Primary, Silent: c.Silent, Behind: c.Behind, Doing: c.Doing}, a.saxo.Load()
	a.state.At, a.state.Server, a.state.Release, a.state.Leads, a.state.Online = time.Now().UTC(), a.settings.Name, a.Release, o.Leads, s.Online
	a.state.Vote.By, a.state.Refusal, a.state.ByOrder = a.settings.VoteBy, a.rules.Refusal(s), a.rules.AwaitsOrder()
	if a.state.Vote.Voters = 0; o.Leads {
		a.state.Vote.Voters = int(a.voters.Load())
	}
	a.documented()
	own := a.ownNow()
	own.Refusal = a.rules.Unfit(s)
	a.lately.Store(own)
}

func (a *Agent) documented() {
	a.state.Members = a.known.Load().members // known before the vote answers for the first time
	if d := a.rules.Seen(); d != nil {
		a.state.Leader, a.state.Term, a.state.Ready, a.state.Hold, a.state.Members, a.state.History = d.Leader, d.Term, d.Ready, d.Hold, d.Members, d.History
	}
	why := a.over.Load()
	if a.state.LeftBehind = why != nil; why != nil {
		a.state.Refusal = *why
		if a.state.Leader == a.settings.Name {
			a.state.Leader = "" // it led by the vote that it knows, which is over
		}
	}
}

// State is what this server knows now.
func (a *Agent) State(ctx context.Context) (s State, err error) {
	if err := a.inLoop(ctx, func() { a.documented(); s = a.state }); err != nil {
		return s, err
	}
	s.Members, s.History, s.Reached, s.Coming = append([]cluster.Member{}, s.Members...), slices.Clone(s.History), map[string]Reached{}, a.door.waiting()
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
func (a *Agent) standsBy() {
	a.state.At, a.state.Server, a.state.Release, a.state.VoteOnly, a.state.Online = time.Now().UTC(), a.settings.Name, a.Release, true, a.online.Load()
	a.state.Vote.By = a.settings.VoteBy
	a.documented()
	a.lately.Store(a.ownNow())
}

// looksOutside sees every few seconds whether the internet and Saxo are reached: apart from the other servers, one of which may
// take long not to answer.
func (a *Agent) looksOutside(ctx context.Context) {
	for {
		seen, next := a.Outside(ctx), lookedEvery
		if ctx.Err() != nil {
			return // cut short: it says nothing
		}
		if seen.Saxo {
			a.missed.Store(0)
		} else {
			a.missed.Add(1)
			next = lookedAgain
		}
		a.online.Store(seen.Internet)
		a.saxo.Store(seen.Saxo)
		if pause.For(ctx, min(next, a.Timing.Lead/3)) != nil {
			return
		}
	}
}

// looks sees every few seconds whether the other servers are reached. One that takes long not to answer keeps no other waiting.
func (a *Agent) looks(ctx context.Context) {
	var all sync.WaitGroup
	defer all.Wait()
	asked := map[string]chan struct{}{} // by key: closed once it answered, or was given up
	for {
		known := a.known.Load()
		for _, m := range slices.Concat(known.members, known.behind) {
			if last := asked[m.Key]; m.Key == a.key.Print() || last != nil && !isOver(last) {
				continue
			}
			done := make(chan struct{})
			asked[m.Key] = done
			all.Go(func() {
				defer close(done)
				fault.Guard(a.Log, "Looking at "+m.Name+" failed", func() { _ = a.look(ctx, m) })
			})
		}
		if !a.met.Load() {
			first, end := context.WithTimeout(ctx, min(askWithin, a.Timing.Lead/5))
			for _, one := range asked {
				select {
				case <-one:
				case <-first.Done():
				}
			}
			end()
			a.met.Store(true)
		}
		if pause.For(ctx, a.looked()) != nil {
			return
		}
	}
}

// looked is how often the other servers are looked at.
func (a *Agent) looked() time.Duration { return min(lookedEvery, a.Timing.Lead/3) }

func isOver(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// hello is what two agents say to each other: a server that only votes learns so who the others are.
type hello struct {
	Release string           `json:"release"`
	Saxo    bool             `json:"saxo"`
	Leader  string           `json:"leader,omitempty"` // as the vote gives it, with its term
	Term    int64            `json:"term,omitempty"`
	Serial  int64            `json:"serial"`
	Behind  bool             `json:"behind,omitempty"` // the one that is told was left behind as that lead was taken
	Members []cluster.Member `json:"members"`
	Own     *Own             `json:"own,omitempty"`
}

// says is what this server says to another: to one that was left behind, and removed since, only who leads.
func (a *Agent) says(key string) hello {
	known := a.known.Load()
	m, is := known.by(func(m cluster.Member) bool { return m.Key == key })
	said := hello{Leader: known.leader, Term: known.Term, Serial: known.Serial, Behind: !is || m.Lost}
	if is {
		said.Release, said.Saxo, said.Members, said.Own = a.Release, a.saxo.Load(), known.members, a.own()
	}
	return said
}

// look asks another server what it knows, and keeps what it says of itself.
func (a *Agent) look(ctx context.Context, m cluster.Member) error {
	limited, end := context.WithTimeout(ctx, askWithin)
	defer end()
	began := time.Now()
	var said hello
	err := call(limited, a.client(m), "/hello", a.says(m.Key), &said)
	took := time.Since(began)
	if err == nil {
		a.hears(ctx, m, said)
	}
	if now, is := a.named(m.Name); !is || now.Key != m.Key {
		return err // it was removed: another may have come under its name since
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := a.reached[m.Name]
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
	return err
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
		known, key := a.known.Load(), link.From(r.Context()).Key
		has := func(m cluster.Member) bool { return m.Key == key }
		if m, is := known.by(has); is {
			a.hears(r.Context(), m, said)
			a.isTold(r.Context(), m, said)
		} else if i := slices.IndexFunc(known.behind, has); i >= 0 {
			a.hears(r.Context(), known.behind[i], said)
		}
		reply(w, a.says(key))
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
	mux.HandleFunc("POST /last-files", func(w http.ResponseWriter, r *http.Request) {
		if a.db == nil || link.From(r.Context()).Name != a.known.Load().leader {
			refuse(w, http.StatusForbidden, errors.New("The server that leads alone may ask for this."))
			return
		}
		answer(w, nil, a.copiesNow(r.Context()))
	})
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
		if a.settings.VoteBy != ByServers {
			refuse(w, http.StatusNotFound, errors.New("The servers of this cluster do not vote: a bucket holds the vote."))
		} else if a.quorum == nil || !a.votesWith(link.From(r.Context()).Name) {
			refuse(w, http.StatusForbidden, errors.New("This server does not vote with the one that asks."))
		} else if read(w, r, &asked) {
			ctx, end := context.WithTimeout(r.Context(), voteWithin)
			defer end()
			reply(w, a.quorum.Answer(ctx, asked))
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if link.From(r.Context()).Name == "" && r.URL.Path != "/hello" {
			refuse(w, http.StatusForbidden, errors.New("The one that asks is no longer of the cluster."))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// isTold has a server that only votes, and cannot read the document, take from one that holds WATA's data who is in the cluster.
func (a *Agent) isTold(ctx context.Context, from cluster.Member, said hello) {
	last := a.known.Load().Edition
	if !a.settings.VoteOnly || from.VoteOnly || a.over.Load() != nil || !(cluster.Edition{Term: said.Term, Serial: said.Serial}).After(last) {
		return
	}
	switch {
	case said.Behind:
		a.isLeftBehind(leftBehindBy(cmp.Or(said.Leader, from.Name), said.Term))
	case !slices.ContainsFunc(said.Members, func(one cluster.Member) bool { return one.Key == a.key.Print() }):
		a.isLeftBehind(fmt.Sprintf("%s says that this server is no longer of the cluster: it votes no more. It has to leave the cluster, and to join it again.", from.Name))
	default:
		_ = a.inLoop(ctx, func() { a.learns(cluster.Document{Term: said.Term, Serial: said.Serial, Members: said.Members}) })
	}
}

func (a *Agent) joins() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /join", a.joinRoute)
	return mux
}
