package agent

import (
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster/link"
)

// What becomes of a lead when servers lose one another, and when they find one another again.

// gate is a server's address as the others know it: what comes there is handed on while it is open.
type gate struct {
	mu   sync.Mutex
	shut bool
	open map[net.Conn]struct{}
	to   string
	at   string
	most int64 // that a connection carries to the one that opened it: it waits for the rest for good. 0 for all
}

func gateTo(t *testing.T, to string) *gate {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &gate{open: map[net.Conn]struct{}{}, to: to, at: l.Addr().String()}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go g.hands(t.Context(), c)
		}
	}()
	return g
}

func (g *gate) hands(ctx context.Context, c net.Conn) {
	defer c.Close()
	d, err := new(net.Dialer).DialContext(ctx, "tcp", g.to)
	if err != nil {
		return
	}
	defer d.Close()
	g.mu.Lock()
	shut := g.shut
	g.open[c], g.open[d] = struct{}{}, struct{}{}
	g.mu.Unlock()
	if !shut {
		go func() {
			_, _ = io.Copy(d, c)
			_ = d.Close()
			_ = c.Close()
		}()
		if g.most == 0 {
			_, _ = io.Copy(c, d)
		} else if n, _ := io.CopyN(c, d, g.most); n == g.most {
			<-ctx.Done()
		}
	}
	g.mu.Lock()
	delete(g.open, c)
	delete(g.open, d)
	g.mu.Unlock()
}

// cuts shuts the addresses, or opens them again.
func cuts(yes bool, gates ...*gate) {
	for _, g := range gates {
		g.mu.Lock()
		g.shut = yes
		for c := range g.open {
			if yes {
				_ = c.Close()
			}
		}
		g.mu.Unlock()
	}
}

// createsBehind sets a cluster whose servers vote up on a server that the others know by the address of a gate.
func (s *server) createsBehind(g *gate) {
	s.t.Helper()
	s.hasEnv()
	if err := Creates(s.t.Context(), s.folder, Settings{Name: s.name, Address: g.at, Listen: s.address, VoteBy: ByServers}); err != nil {
		s.t.Fatal(err)
	}
}

// always fails once something is not so, for a while.
func always(t *testing.T, what string, long time.Duration, so func() bool) {
	t.Helper()
	for began := time.Now(); time.Since(began) < long; time.Sleep(20 * time.Millisecond) {
		if !so() {
			t.Fatalf("not any more after %s: %s", time.Since(began).Round(10*time.Millisecond), what)
		}
	}
}

// Two servers that vote. srv1 goes on alone while it is cut off from srv2, and writes what srv2 never sees; it is switched off, and
// srv2 made to lead by force. Whenever srv1 is switched on again, srv2 goes on, and srv1 trades no more.
func TestTheFormerLeaderIsSwitchedOnAfterAnotherWasMadeToLead(t *testing.T) {
	t.Parallel()
	for what, alone := range map[string]bool{"it had gone on alone": true, "it had stopped at once, and was removed since": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			a, b := newServer(t, "srv1"), newServer(t, "srv2")
			ga, gb := gateTo(t, a.address), gateTo(t, b.address)
			data := &copying{all: map[string]*made{}}
			a.createsBehind(ga)
			a.run(nil, data.has("srv1", true))
			until(t, "srv1 leads", a.acts)
			b.comesAt(a, gb.at, false)
			b.run(nil, data.has("srv2", false))
			until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
			if alone {
				cuts(true, ga, gb)
				data.stops("srv2")
				until(t, "srv2 is no longer ready", func() bool { return a.state().Ready == "" })
				always(t, "srv1 goes on alone", 2*swift.Lead, a.acts)
				data.has("srv2", false)
			}
			a.stop()
			data.stops("srv1")
			cuts(false, ga, gb)
			until(t, "srv1 is not reached", func() bool { return b.state().Reached["srv1"].Error != "" })
			if err := b.tell("/lead", switched{true}, nil); err != nil {
				t.Fatal(err)
			}
			until(t, "srv2 leads", b.acts)
			if !alone {
				until(t, "srv1 is written down as lost", func() bool { return b.state().Members[0].Lost })
				if err := b.tell("/remove", named{"srv1"}, nil); err != nil {
					t.Fatal(err)
				}
			}
			a.run(nil, data.has("srv1", true))
			always(t, "srv2 alone trades", 2*swift.Wait, func() bool { return b.acts() && !a.acts() })
			until(t, "srv1 says why it does not", func() bool { return strings.Contains(a.state().Refusal, "srv2 was made to lead by force") })
			if s := a.state(); s.Leader == "srv1" || s.Leads {
				t.Errorf("it still takes itself for the leader: %+v", s)
			}
			if err := a.tell("/lead", switched{true}, nil); err == nil || !strings.Contains(err.Error(), "leave the cluster") {
				t.Errorf("it is made to lead with what it has: %v", err)
			}
			if err := a.tell("/lead", switched{false}, nil); err == nil || !strings.Contains(err.Error(), "srv2 was made to lead by force") {
				t.Errorf("asked to lead, it does not say that it was left behind: %v", err)
			}
			if err := b.tell("/hold", switched{true}, nil); err != nil {
				t.Errorf("srv2 cannot change its cluster any more: %v", err)
			}

			// It knows so for good, and srv2 leads on as its agent is made again.
			a.stop()
			b.stop()
			a.run(nil, data.has("srv1", true))
			always(t, "srv1 does not lead", swift.Lead, func() bool { return !a.acts() })
			b.run(nil, data.has("srv2", true))
			until(t, "srv2 leads again", b.acts)
			always(t, "srv2 alone trades", swift.Wait, func() bool { return b.acts() && !a.acts() })
		})
	}
}

// Three that vote. The third is gone and the link between the two others broken; srv2 is made to lead, though srv1 was not switched
// off. Once they reach each other again, one of them alone goes on: the one the operator chose.
func TestTheLinkComesBackAfterAnotherWasMadeToLead(t *testing.T) {
	t.Parallel()
	a, b, v := newServer(t, "srv1"), newServer(t, "srv2"), newServer(t, "vote")
	ga, gb := gateTo(t, a.address), gateTo(t, b.address)
	data, apart := &copying{all: map[string]*made{}}, &copying{all: map[string]*made{}}
	a.createsBehind(ga)
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comesAt(a, gb.at, false)
	b.run(nil, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	v.comes(a, true)
	v.run(nil, nil)
	until(t, "all three have a vote", func() bool { return a.state().Vote.Voters == 3 && len(b.state().Members) == 3 })
	data.stops("srv2")
	b.stop()
	until(t, "srv2 is no longer ready", func() bool { return a.state().Ready == "" })
	v.stop()
	cuts(true, ga, gb)
	b.run(nil, apart.has("srv2", false))
	until(t, "srv2 reaches nobody", func() bool { s := b.state(); return s.Reached["srv1"].Error != "" && s.Reached["vote"].Error != "" })
	if s := b.state(); len(s.Members) != 3 {
		t.Errorf("it does not know the servers of its cluster before the vote answers: %+v", s.Members)
	}
	if !a.acts() {
		t.Error("srv1, whom nobody may replace, stopped")
	}
	if err := b.tell("/lead", switched{true}, nil); err != nil {
		t.Fatal(err)
	}
	until(t, "srv2 leads", b.acts)
	cuts(false, ga, gb)
	until(t, "srv1 stops", func() bool { return !a.acts() })
	always(t, "srv2 alone trades", 2*swift.Wait, func() bool { return b.acts() && !a.acts() })
	until(t, "srv1 says why", func() bool { return strings.Contains(a.state().Refusal, "by force") })
}

// The leader is all that is left of three. It stops, for want of a majority, and leads again by the operator's order alone.
func TestALeaderThatIsLeftAloneLeadsAgainByOrder(t *testing.T) {
	t.Parallel()
	a, b, v := newServer(t, "srv1"), newServer(t, "srv2"), newServer(t, "vote")
	data := &copying{all: map[string]*made{}}
	a.creates(ByServers)
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(nil, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	v.comes(a, true)
	v.run(nil, nil)
	until(t, "all three have a vote", func() bool { return a.state().Vote.Voters == 3 })
	if err := a.tell("/lead", switched{true}, nil); err == nil || !strings.Contains(err.Error(), "the leader already") {
		t.Errorf("%v", err)
	}
	v.stop()
	always(t, "two of three are enough", swift.Wait, a.acts)
	data.stops("srv2")
	b.stop()
	until(t, "srv1 stops, which cannot say that srv2 is gone", func() bool { return !a.acts() })
	always(t, "it does not lead by itself", swift.Wait, func() bool { return !a.acts() })
	if err := a.tell("/lead", switched{false}, nil); err == nil || !strings.Contains(err.Error(), "led last") || !strings.Contains(err.Error(), "by force") {
		t.Errorf("asked to lead, it says nothing of what it waits for: %v", err)
	}
	if err := a.tell("/lead", switched{true}, nil); err != nil {
		t.Fatal(err)
	}
	until(t, "srv1 leads again", a.acts)
	until(t, "the two others are written down as lost", func() bool {
		m := a.state().Members
		return len(m) == 3 && !m[0].Lost && m[1].Lost && m[2].Lost
	})
	for _, one := range []string{"srv2", "vote"} {
		if err := a.tell("/remove", named{one}, nil); err != nil {
			t.Errorf("%v", err)
		}
	}
	// What the third knows would let srv2 lead beside it: it is told, removed as it is, and votes no more.
	v.run(nil, nil)
	until(t, "the third knows", func() bool { return strings.Contains(v.state().Refusal, "by force") })
	b.run(nil, data.has("srv2", false))
	always(t, "srv1 alone trades", 2*swift.Wait, func() bool { return a.acts() && !b.acts() })
}

// Whichever server the vote was on, it follows the lead, and leaves with a server that leaves. What waits may then end.
func TestTheLeaderGoesOnWhenTheServerThatWaitsEnds(t *testing.T) {
	t.Parallel()
	a, b, v := newServer(t, "srv1"), newServer(t, "srv2"), newServer(t, "vote")
	data := &copying{all: map[string]*made{}}
	a.creates(ByServers)
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(nil, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	v.comes(a, true)
	v.run(nil, nil)
	until(t, "all three have a vote", func() bool { return a.state().Vote.Voters == 3 && len(v.state().Members) == 3 })
	if err := a.tell("/remove", named{"vote"}, nil); err != nil {
		t.Fatal(err)
	}
	until(t, "the leader alone votes", func() bool { s := a.state(); return len(s.Members) == 2 && s.Vote.Voters == 1 })
	v.stop()

	until(t, "the lead is given to srv2", func() bool { return a.tell("/give", named{"srv2"}, nil) == nil })
	until(t, "srv2 leads", b.acts)
	until(t, "the vote is srv2's", func() bool { return b.state().Vote.Voters == 1 })
	until(t, "srv1 is ready", func() bool { return b.state().Ready == "srv1" })
	data.stops("srv1")
	a.stop()
	always(t, "srv2 goes on", 2*swift.Wait, b.acts)
	if err := b.tell("/remove", named{"srv1"}, nil); err != nil {
		t.Errorf("%v", err)
	}
}

// Whoever only votes is given no page of the console, which stands for the operator who signed in there.
func TestTheConsoleIsShownToServersOfWATAAlone(t *testing.T) {
	t.Parallel()
	a, v := newServer(t, "srv1"), newServer(t, "vote")
	a.hasConsole()
	data := &copying{all: map[string]*made{}}
	a.creates(ByServers)
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	a.shows("srv1's page")
	v.comes(a, true)
	key, err := link.KeyIn(v.folder)
	if err != nil {
		t.Fatal(err)
	}
	c, err := link.Dial(t.Context(), key, a.address, a.key(), link.Pages)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if text, _ := io.ReadAll(c); len(text) > 0 {
		t.Errorf("%q", text)
	}
}
