package vote

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/raft"

	"github.com/IOITI/wata/internal/cluster/clustertest"
)

// stream is a server's own port, on this machine.
func dial(ctx context.Context, address string) (net.Conn, error) {
	return new(net.Dialer).DialContext(ctx, "tcp", address)
}

// everywhere is a port open on each of a server's addresses, as the real one: what it is bound to is no way to reach it.
type everywhere struct{ net.Listener }

func (e everywhere) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv6unspecified, Port: e.Listener.Addr().(*net.TCPAddr).Port}
}

// assembly is some servers that vote, in one process. The link between two of them can be cut.
type assembly struct {
	t      *testing.T
	folder string
	seats  map[string]*Quorum // by address
	at     map[string]string  // the address of each name

	mu   sync.Mutex
	cut  [2]string // the two addresses between which nothing goes
	over chan struct{}
	open map[net.Conn][2]string
}

// lost waits for as long as nothing can be answered where a link is cut, and says that it is.
func (a *assembly) lost(ctx context.Context, from, to string) bool {
	a.mu.Lock()
	cut, over := a.cut == [2]string{from, to} || a.cut == [2]string{to, from}, a.over
	a.mu.Unlock()
	if cut {
		select {
		case <-ctx.Done():
		case <-over:
		}
	}
	return cut
}

// cuts breaks the link between two servers until the end of the test.
func (a *assembly) cuts(one, other string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cut, a.over = [2]string{a.at[one], a.at[other]}, make(chan struct{})
	a.t.Cleanup(func() { close(a.over) })
	for c, ends := range a.open {
		if ends == a.cut || ends == [2]string{a.cut[1], a.cut[0]} {
			_ = c.Close()
		}
	}
}

func (a *assembly) dials(from string) func(ctx context.Context, address string) (net.Conn, error) {
	return func(ctx context.Context, address string) (net.Conn, error) {
		if a.lost(ctx, from, address) {
			return nil, errors.New("cut")
		}
		c, err := dial(ctx, address)
		if err == nil {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.open == nil {
				a.open = map[net.Conn][2]string{}
			}
			a.open[c] = [2]string{from, address}
		}
		return c, err
	}
}

func (a *assembly) sit(name string, voters ...Voter) *Quorum {
	a.t.Helper()
	address := a.at[name]
	if address == "" {
		address = clustertest.Address(a.t) // where it may sit again
	}
	listens, err := new(net.ListenConfig).Listen(a.t.Context(), "tcp", address)
	if err != nil {
		a.t.Fatal(err)
	}
	a.at[name] = listens.Addr().String()
	if len(voters) == 1 && voters[0].Address == "" {
		voters[0].Address = a.at[name]
	}
	q, err := Sit(Seat{
		Name: name, Address: a.at[name], Folder: filepath.Join(a.folder, name), Votes: everywhere{listens}, Dial: a.dials(a.at[name]), Log: a.t.Output(),
		Pass: func(ctx context.Context, address string, request []byte) ([]byte, error) {
			if a.lost(ctx, a.at[name], address) {
				return nil, errors.New("cut")
			}
			if other := a.seats[address]; other != nil {
				return other.Answer(ctx, request), nil
			}
			return nil, errors.New("nobody there")
		},
	}, voters...)
	if err != nil {
		a.t.Fatal(err)
	}
	a.seats[a.at[name]] = q
	return q
}

func (a *assembly) leaves(name string) {
	a.t.Helper()
	q := a.seats[a.at[name]]
	delete(a.seats, a.at[name])
	if err := q.Close(); err != nil {
		a.t.Error(err)
	}
}

func assemble(t *testing.T) *assembly {
	a := &assembly{t: t, folder: t.TempDir(), seats: map[string]*Quorum{}, at: map[string]string{}}
	first := a.sit("a", Voter{Name: "a"})
	a.until("a votes", func() bool { _, err := first.Read(t.Context()); return errors.Is(err, ErrNone) })
	for _, name := range []string{"b", "c"} {
		a.sit(name)
		if err := first.Add(t.Context(), Voter{Name: name, Address: a.at[name]}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for name, address := range a.at {
			if a.seats[address] != nil {
				a.leaves(name)
			}
		}
	})
	for _, q := range a.seats {
		a.until("each knows the others", func() bool { _, err := q.Read(t.Context()); return errors.Is(err, ErrNone) })
	}
	return a
}

func (a *assembly) of(name string) *Quorum { return a.seats[a.at[name]] }

func (a *assembly) until(what string, so func() bool) {
	a.t.Helper()
	for end := time.Now().Add(20 * time.Second); !so(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			a.t.Fatalf("not after 20 s: %s", what)
		}
	}
}

func TestThreeServersHoldOnePaper(t *testing.T) {
	a := assemble(t)
	holdsOnePaper(t, a.of("a"), a.of("b"), a.of("c"))
}

func TestTheVoteGoesOnWithoutOneServerAndNotWithoutTwo(t *testing.T) {
	a := assemble(t)
	if _, err := a.of("b").Replace(t.Context(), 0, paper(1, "b's")); err != nil {
		t.Fatal(err)
	}
	a.leaves("a") // which ordered the votes
	a.until("the two others go on", func() bool {
		stands, err := a.of("b").Replace(t.Context(), 1, paper(2, "b's next"))
		return err == nil && stands.Text == "b's next"
	})
	a.leaves("c")
	short, end := context.WithTimeout(t.Context(), 3*time.Second)
	defer end()
	if stands, err := a.of("b").Replace(short, 2, paper(3, "alone")); err == nil {
		t.Fatalf("one server of three votes alone: %+v", stands)
	}
	// They come back, with what they wrote down, at the addresses they had.
	a.sit("a")
	a.sit("c")
	a.until("all three know what was voted", func() bool {
		for _, q := range a.seats {
			if stands, err := q.Read(t.Context()); err != nil || stands.Serial < 2 {
				return false
			}
		}
		return true
	})
}

// The one that orders the votes ends as soon as the last was taken, before the others hear that it was. The next one knows of it all
// the same from its first answer on: a server that comes back would otherwise take itself for one that was left behind.
func TestTheFirstReadAfterAnElectionKnowsOfTheLastVote(t *testing.T) {
	a := assemble(t)
	orders := func() *Quorum {
		for _, q := range a.seats {
			if q.raft.State() == raft.Leader {
				return q
			}
		}
		return nil
	}
	for serial := range int64(3) {
		a.until("one orders the votes", func() bool { return orders() != nil })
		last := orders()
		if _, err := last.Replace(t.Context(), serial, paper(serial+1, last.name)); err != nil {
			t.Fatal(err)
		}
		a.leaves(last.name)
		for began := time.Now(); ; {
			next := orders()
			if next == nil {
				if time.Since(began) > 20*time.Second {
					t.Fatal("nobody orders the votes")
				}
				continue
			}
			if stands, err := next.Read(t.Context()); err == nil || errors.Is(err, ErrNone) {
				if stands.Serial != serial+1 {
					t.Errorf("%s was the last to be voted, and %s reads %d", last.name, next.name, stands.Serial)
				}
				break
			}
		}
		a.sit(last.name)
	}
}

// An agent that is made again ends its vote before it begins another, and takes up its lead only if that has not run out meanwhile.
// What Raft asked of a server that is off, or over a link that is cut, is not waited for: it gives each ten seconds.
func TestASeatIsLeftAtOnceWhateverTheOthersAreAsked(t *testing.T) {
	for what, dials := range map[string]func(ctx context.Context) (net.Conn, error){
		"a server that cannot be reached": func(ctx context.Context) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		"a server that answers nothing": func(context.Context) (net.Conn, error) {
			here, there := net.Pipe()
			go func() { _, _ = io.Copy(io.Discard, there) }()
			return here, nil
		},
	} {
		t.Run(what, func(t *testing.T) {
			listens, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			asked := make(chan struct{}, 100)
			seat := Seat{Name: "a", Address: listens.Addr().String(), Folder: t.TempDir(), Votes: listens, Log: t.Output(), Dial: func(ctx context.Context, _ string) (net.Conn, error) {
				asked <- struct{}{}
				return dials(ctx)
			}}
			q, err := Sit(seat, Voter{Name: "a", Address: seat.Address})
			if err != nil {
				t.Fatal(err)
			}
			new(assembly{t: t}).until("a votes", func() bool { _, err := q.Read(t.Context()); return errors.Is(err, ErrNone) })
			if err := q.Add(t.Context(), Voter{Name: "b", Address: "192.0.2.1:7443", Listens: true}); err != nil {
				t.Fatal(err)
			}
			<-asked
			time.Sleep(100 * time.Millisecond) // for what is asked to be on its way
			began := time.Now()
			if err := q.Close(); err != nil || time.Since(began) > 3*time.Second {
				t.Errorf("left after %s: %v", time.Since(began).Round(time.Millisecond), err)
			}
		})
	}
}

// The server that leads WATA need not be the one that orders the votes. The link between those two may break while both still
// reach the third.
func TestAVoteGoesByTheThirdServerWhereALinkIsBroken(t *testing.T) {
	a := assemble(t)
	if _, err := a.of("b").Replace(t.Context(), 0, paper(1, "b's")); err != nil {
		t.Fatal(err)
	}
	a.cuts("a", "b") // a orders the votes, and goes on doing so with c
	limited, end := context.WithTimeout(t.Context(), 4*time.Second)
	defer end()
	began := time.Now()
	if stands, err := a.of("b").Replace(limited, 1, paper(2, "b's next")); err != nil || stands.Text != "b's next" {
		t.Errorf("as soon as the link is cut: %+v, %v", stands, err)
	}
	t.Logf("voted in %s", time.Since(began).Round(time.Millisecond))
	time.Sleep(3 * time.Second) // b has no news of who orders the votes by now
	for serial := int64(2); serial < 6; serial++ {
		stands, err := a.of("b").Replace(t.Context(), serial, paper(serial+1, "b goes on"))
		if err != nil || stands.Text != "b goes on" || stands.Serial != serial+1 {
			t.Errorf("%+v, %v", stands, err)
		}
	}
	if stands, err := a.of("a").Read(t.Context()); err != nil || stands.Serial != 6 {
		t.Errorf("%+v, %v", stands, err)
	}
	// Asked for something that cannot be, the server that decides says so: nobody else is waited for.
	if err := a.of("b").Add(t.Context(), Voter{}); err == nil {
		t.Error("a server without a name votes")
	}
}

// With two servers, the one that leads WATA has the only vote: it is given with the lead, and the other may then end.
func TestTheOnlyVoteIsGivenToAnotherServer(t *testing.T) {
	a := &assembly{t: t, folder: t.TempDir(), seats: map[string]*Quorum{}, at: map[string]string{}}
	first := a.sit("a", Voter{Name: "a"})
	a.until("a votes", func() bool { _, err := first.Read(t.Context()); return errors.Is(err, ErrNone) })
	second := a.sit("b")
	defer a.leaves("b")
	if err := first.Add(t.Context(), Voter{Name: "b", Address: a.at["b"], Listens: true}); err != nil {
		t.Fatal(err)
	}
	a.until("b is told", func() bool { _, err := second.Read(t.Context()); return errors.Is(err, ErrNone) })
	if err := errors.Join(second.Add(t.Context(), Voter{Name: "b", Address: a.at["b"]}), second.Demote(t.Context(), "a")); err != nil {
		t.Fatal(err)
	}
	a.until("b votes, and a is told", func() bool {
		stands, err := second.Read(t.Context())
		if err == nil || errors.Is(err, ErrNone) {
			_, err = second.Replace(t.Context(), stands.Serial, paper(stands.Serial+1, "b's"))
		}
		told, wrong := first.Read(t.Context())
		return err == nil && wrong == nil && told.Text == "b's"
	})
	voters, err := second.Voters()
	if err != nil || len(voters) != 2 {
		t.Fatalf("%+v, %v", voters, err)
	}
	for _, one := range voters {
		if one.Listens != (one.Name == "a") {
			t.Errorf("%+v", voters)
		}
	}
	a.leaves("a")
	stands, err := second.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Replace(t.Context(), stands.Serial, paper(stands.Serial+1, "alone")); err != nil {
		t.Errorf("the end of the server that waits stops the vote: %v", err)
	}
}

func TestAServerThatIsRemovedVotesNoMore(t *testing.T) {
	a := assemble(t)
	if err := a.of("b").Remove(t.Context(), "c"); err != nil {
		t.Fatal(err)
	}
	a.until("two are left", func() bool { voters, err := a.of("a").Voters(); return err == nil && len(voters) == 2 })
}

// Back to one server: those that are removed may order the votes themselves, and the one that is left decides alone.
func TestTheLastServerDecidesAloneOnceTheOthersAreRemoved(t *testing.T) {
	a := assemble(t)
	last := a.of("b")
	for i, one := range []string{"a", "c"} { // a orders the votes at first
		if err := last.Remove(t.Context(), one); err != nil {
			t.Fatal(err)
		}
		a.until("one is written after "+one, func() bool {
			limited, end := context.WithTimeout(t.Context(), time.Second)
			defer end()
			_, err := last.Replace(limited, int64(i), paper(int64(i+1), one))
			return err == nil
		})
		a.leaves(one)
	}
	if voters, err := last.Voters(); err != nil || len(voters) != 1 {
		t.Errorf("%+v, %v", voters, err)
	}
	if stands, err := last.Replace(t.Context(), 2, paper(3, "alone")); err != nil || stands.Text != "alone" {
		t.Errorf("%+v, %v", stands, err)
	}
}

func TestWhatCannotBeReadIsAnsweredInWords(t *testing.T) {
	a := assemble(t)
	for asked, said := range map[string]string{
		"{":                `{"error":"The request cannot be read."}`,
		`{"do":"drop"}`:    `{"error":"The servers that vote do not know this request."}`,
		`{"do":"replace"}`: `{"error":"A document follows the one it replaces by one serial."}`,
	} {
		if got := string(a.of("a").Answer(t.Context(), []byte(asked))); got != said {
			t.Errorf("%s: %s", asked, got)
		}
	}
}

// What was voted takes a bounded place, and is the operator's alone to read.
func TestWhatWasVotedIsSummedUp(t *testing.T) {
	a := &assembly{t: t, folder: t.TempDir(), seats: map[string]*Quorum{}, at: map[string]string{}}
	q := a.sit("a", Voter{Name: "a"})
	a.until("it votes", func() bool { _, err := q.Read(t.Context()); return errors.Is(err, ErrNone) })
	for serial := range int64(20) {
		if _, err := q.Replace(t.Context(), serial, paper(serial+1, "x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.raft.Snapshot().Error(); err != nil {
		t.Fatal(err)
	}
	a.leaves("a")
	q = a.sit("a")
	defer a.leaves("a")
	a.until("it remembers", func() bool { stands, err := q.Read(t.Context()); return err == nil && stands.Serial == 20 })
	if at, err := os.Stat(filepath.Join(a.folder, "a")); err != nil || at.Mode().Perm() != 0o700 {
		t.Errorf("%v, %v", at.Mode(), err)
	}
}
