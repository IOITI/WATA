package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/lease"
)

// How the lead moves by order, and the way of the database's copies.

// gives has this server, which leads, give the lead to another that is ready.
func (a *Agent) gives(ctx context.Context, to string) error {
	var wrong error
	if err := a.inLoop(ctx, func() {
		now, err := lease.Clock()
		if err == nil {
			err = a.rules.Yield(now, to)
		}
		if wrong = err; err == nil {
			a.Log.Info(fmt.Sprintf("The lead is given to %s, by order.", to))
		}
	}); err != nil {
		return err
	}
	return wrong
}

// asksTheLead asks the server that leads for its lead.
func (a *Agent) asksTheLead(ctx context.Context) error {
	leader, is := a.named(a.known.Load().leader)
	switch {
	case !is:
		return errors.New("This server does not know who leads.")
	case leader.Name == a.settings.Name:
		return errors.New("This server is the leader already.")
	}
	err := call(ctx, a.client(leader), "/give", struct{}{}, nil)
	if refused := (*refusal)(nil); err != nil && !errors.As(err, &refused) {
		return fmt.Errorf("%s leads and does not answer (%w). If it is off and stays off, this server can lead by force.", leader.Name, err)
	}
	return err
}

// forces has this server lead whatever the others say: the one that led is off, and the operator says that it stays off.
func (a *Agent) forces(ctx context.Context) error {
	switch {
	case a.db == nil:
		return errors.New("This server only votes: it cannot lead.")
	case a.known.Load().leader == a.settings.Name:
		return errors.New("This server is the leader already.")
	case a.db.Look().Primary:
		return errors.New("This server's data are those of when it led itself: they lack what was written since. It cannot lead with them.")
	}
	if leader, is := a.named(a.known.Load().leader); is && a.reachedNow(leader.Name) {
		return fmt.Errorf("%s leads, and answers: have it give the lead, or switch it off first.", leader.Name)
	}
	if a.quorum != nil {
		limited, end := context.WithTimeout(ctx, askWithin)
		defer end()
		if _, err := a.quorum.Read(limited); errors.Is(err, vote.ErrNoMajority) || errors.Is(err, context.DeadlineExceeded) {
			var wrong error
			if err := a.inLoop(ctx, func() {
				a.settings.Forced = Rebuilds
				wrong = a.settings.Save(a.Folder)
			}); err != nil || wrong != nil {
				return errors.Join(err, wrong)
			}
			a.Log.Warn("This server takes the lead by order, and votes alone from now on.")
			a.again.Store(true)
			time.AfterFunc(stepEvery, a.ends) // once the operator is answered
			return nil
		}
	}
	var wrong error
	if err := a.inLoop(ctx, func() { wrong = a.rules.Force() }); err != nil {
		return err
	}
	return wrong
}

// losesTheOthers writes down that the others were left behind.
func (a *Agent) losesTheOthers(d *cluster.Document) error {
	for i := range d.Members {
		d.Members[i].Lost = d.Members[i].Name != a.settings.Name
	}
	return nil
}

func (a *Agent) reachedNow(name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := a.reached[name]
	return seen.Error == "" && time.Since(seen.At) < 2*lookedEvery
}

// givesForSaxo has a leader that does not reach Saxo any more give the lead to a ready server that does.
func (a *Agent) givesForSaxo(now time.Duration) {
	if a.saxo.Load() || !a.rules.Leading(now) {
		a.saxoAt = time.Now()
		return
	}
	d := a.rules.Seen()
	if d.Ready == "" || d.Hold || a.missed.Load() < missesOfIt || time.Since(a.saxoAt) < withoutSaxo*a.Timing.Lead/cluster.Usual.Lead || time.Since(a.gaveAt) < givesAgain {
		return
	}
	a.mu.Lock()
	theirs := a.reached[d.Ready].Saxo
	a.mu.Unlock()
	if !theirs || !a.reachedNow(d.Ready) {
		return
	}
	if a.rules.Yield(now, d.Ready) == nil {
		a.gaveAt = time.Now()
		a.Log.Warn(fmt.Sprintf("This server does not reach Saxo, and %s does: the lead is given to it.", d.Ready))
	}
}

// hears takes in that another server knows of a later term than the vote gives here: an operator had it lead by force, and what
// is voted here was left behind. Two would lead otherwise, each by a vote of its own.
func (a *Agent) hears(ctx context.Context, m cluster.Member, said hello) {
	if a.settings.VoteBy != ByServers || a.settings.VoteOnly || m.VoteOnly || said.Term <= a.known.Load().term {
		return
	}
	if a.quorum != nil { // it may only be late
		limited, end := context.WithTimeout(ctx, askWithin)
		defer end()
		paper, err := a.quorum.Read(limited)
		if err != nil {
			return
		}
		d, err := paper.Open(a.settings.Cluster, a.settings.Secret)
		if err != nil || d.Term >= said.Term {
			return
		}
	}
	why := fmt.Sprintf("%s was made to lead by force (term %d), without this server. It has to leave the cluster, and to join it again.", said.Leader, said.Term)
	if a.over.Swap(&why) == nil {
		a.Log.Error(why)
	}
}

func (a *Agent) dialsCopy(ctx context.Context, name string) (net.Conn, error) {
	m, is := a.named(name)
	if !is {
		return nil, fmt.Errorf("No server of the cluster is called %q.", name)
	}
	return link.Dial(ctx, a.key, m.Address, m.Key, link.Copy)
}

func (a *Agent) received(ctx context.Context, name string) (said string, err error) {
	m, is := a.named(name)
	if !is {
		return "", fmt.Errorf("No server of the cluster is called %q.", name)
	}
	err = call(ctx, a.client(m), "/received", struct{}{}, &said)
	return said, err
}

// copies hands to the database those who copy it.
func (a *Agent) copies(ctx context.Context) {
	coming := a.port.On(link.Copy)
	for {
		c, err := coming.Accept()
		if err != nil {
			return
		}
		from, is := c.(*link.Conn)
		if !is {
			_ = c.Close()
			continue
		}
		if m, known := a.named(from.Name); !known || m.VoteOnly || m.Lost {
			_ = c.Close()
			continue
		}
		go func() {
			if err := a.db.Lets(ctx, c, from.Name); err != nil {
				a.Log.Warn(fmt.Sprintf("%s was let copy nothing: %s", from.Name, err))
			}
		}()
	}
}

// dataOthers are the other servers that hold WATA's data.
func (a *Agent) dataOthers() (names []string) {
	for _, m := range a.known.Load().members {
		if !m.VoteOnly && !m.Lost && m.Name != a.settings.Name {
			names = append(names, m.Name)
		}
	}
	return names
}
