package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/mirror"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// How the lead moves by order, and the way of the database's copies.

const (
	programsEnd   = 3 * time.Second  // what those of a server that gives the lead have to end
	lastCopyLasts = 15 * time.Second // of the files, before the lead is given without it
)

// gives has this server, which leads, give the lead to another that is ready.
func (a *Agent) gives(ctx context.Context, to string) error {
	if m, is := a.named(to); is && a.leading.Load() && a.known.Load().ready == to {
		_ = a.look(ctx, m) // as it is now
		why := a.cannotLead(to)
		if why == "" {
			why = a.lacksFiles(to)
		}
		if why != "" {
			return errors.New(why)
		}
	}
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

// cannotLead says why another server could not take the lead if it were given now, "" when it could. This server lets the lead go
// before the other one has it: given to one that does not learn so from the vote, nobody would lead.
func (a *Agent) cannotLead(to string) string {
	own := a.lately.Load()
	a.mu.Lock()
	seen := a.reached[to]
	a.mu.Unlock()
	switch theirs := seen.Own; {
	case own == nil || own.Vote.Error != "" || time.Since(own.Vote.At) > a.Timing.Lead:
		return "The vote does not answer this server: the lead cannot be given now."
	case theirs == nil || !a.reachedNow(to):
		return fmt.Sprintf("%s does not answer: the lead cannot be given to it now.", to)
	case theirs.Vote.Error != "" || theirs.At.Sub(theirs.Vote.At) > a.Timing.Lead:
		return fmt.Sprintf("The vote does not answer %s, which would not learn that it leads: the lead cannot be given to it now.", to)
	case !theirs.Online:
		return fmt.Sprintf("%s does not reach the internet: the lead cannot be given to it now.", to)
	}
	return ""
}

// lacksFiles says which of the files another server never had whole, or not lately, "" when it has them: what it lacks would stay
// behind.
func (a *Agent) lacksFiles(to string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	own := a.reached[to].Own
	if own == nil {
		return fmt.Sprintf("%s does not say which files it has: the lead cannot be given to it now.", to)
	}
	for _, set := range mirror.Sets {
		theirs, why := own.Files[set.Name], ""
		if theirs.Error != "" {
			why = " Now: " + theirs.Error
		}
		switch {
		case theirs.At.IsZero():
			return fmt.Sprintf("%s has not copied all of WATA's files yet (%s): the lead can be given to it once it has.%s", to, set.Name, why)
		case own.At.Sub(theirs.At) > cluster.FilesLast[set.Name]:
			return fmt.Sprintf("%s has WATA's files (%s) as they were at %s UTC: the lead can be given to it once it has those of now.%s",
				to, set.Name, theirs.At.UTC().Format("15:04:05"), why)
		}
	}
	return ""
}

// handsOver has the server that is to lead copy the files once more, when the programs of this one have ended and write nothing
// more. What it gives says whether that is over: done, or not within its time, for which nobody is to wait.
func (a *Agent) handsOver(ctx context.Context, to string) *atomic.Bool {
	over := &atomic.Bool{}
	go func() {
		defer over.Store(true)
		m, is := a.named(to)
		if !is || pause.For(ctx, min(programsEnd, a.Timing.Lead/5)) != nil {
			return
		}
		limited, end := context.WithTimeout(ctx, lastCopyLasts)
		defer end()
		if err := call(limited, a.client(m), "/last-files", nil, nil); err != nil && ctx.Err() == nil {
			a.Log.Warn(fmt.Sprintf("%s did not copy the last of the files before it leads: %s", to, err))
		}
	}()
	return over
}

// asksTheLead asks the server that leads for its lead.
func (a *Agent) asksTheLead(ctx context.Context) error {
	leader, is := a.named(a.known.Load().leader)
	led := is && leader.Name == a.settings.Name
	switch why := a.over.Load(); {
	case why != nil:
		return errors.New(*why)
	case !is:
		return errors.New("This server does not know who leads.")
	case led && a.leading.Load():
		return errors.New("This server is the leader already.")
	case led && a.apart.Load():
		return errors.New("This server led last, and votes alone since it was told to lead by force: it leads by such an order only. If that could not be done in time, give it again.")
	case led && a.quorum != nil:
		return errors.New("This server led last: it leads again by itself, once enough of the servers that vote answer it, and its database does. If the others are off and stay off, it can lead by force.")
	case led:
		return errors.New("This server led last: it leads again by itself, once the bucket and its database answer.")
	}
	err := call(ctx, a.client(leader), "/give", struct{}{}, nil)
	if refused := (*refusal)(nil); err != nil && !errors.As(err, &refused) {
		return fmt.Errorf("%s leads and does not answer (%w). If it is off and stays off, this server can lead by force.", leader.Name, err)
	}
	return err
}

// forces has this server lead whatever the others say: the one that led is off, and the operator says that it stays off. A leader
// that lost the majority for good goes on by the same order, whether it had to stop, or goes on until its agent starts again since
// nobody may take over. So does one that was given it before, and could not lead in time.
func (a *Agent) forces(ctx context.Context) error {
	if a.db == nil {
		return errors.New("This server only votes: it cannot lead.")
	}
	known, copies := a.known.Load(), a.db.Look()
	led := known.leader == a.settings.Name
	switch why := a.over.Load(); {
	case why != nil:
		return fmt.Errorf("%s If that one is lost for good, this server can only begin again with the data that it has: have it leave the cluster, then set one up on it.", *why)
	case a.leading.Load() && a.quorum == nil:
		return errors.New("This server is the leader already.")
	case copies.Silent:
		return errors.New("This server's database does not answer: it cannot lead without it.")
	case copies.Primary && !led:
		return errors.New("This server's data are those of when it led itself: they lack what was written since. It cannot lead with them.")
	}
	if leader, is := a.named(known.leader); is && !led && a.answers(ctx, leader) {
		return fmt.Errorf("%s leads, and answers: have it give the lead, or switch it off first.", leader.Name)
	}
	if said := a.later.Load(); said != nil && a.answers(ctx, said.from) {
		return fmt.Errorf("%s knows of a later lead than the vote gives here (%s, term %d), and answers: have that one give the lead, or switch it off first.",
			said.from.Name, said.leader, said.term)
	}
	switch {
	case a.quorum != nil && !a.votesAnswer(ctx):
		if name := a.anotherAnswers(); name != "" && a.leading.Load() {
			return fmt.Errorf("%s answers this server, which goes on leading meanwhile: the vote may come back by itself. If it does not, switch %s off, and give this order again.", name, name)
		}
		return a.votesAlone(ctx)
	case a.leading.Load():
		return errors.New("This server is the leader already.")
	case led && a.quorum == nil:
		return errors.New("This server led last: it leads again as soon as the bucket answers. If that one is lost for good, this server can only go on alone " +
			"(watacluster leave --alone --force), once the others are off and stay off.")
	case led && !a.apart.Load():
		return errors.New("This server led last, and the servers that vote answer: it leads again by itself.")
	}
	var wrong error
	if err := a.inLoop(ctx, func() {
		now, err := lease.Clock()
		if err == nil {
			err = a.rules.Force(now)
		}
		wrong = err
	}); err != nil {
		return err
	}
	return wrong
}

// answers says whether another server does now, whatever was seen of it before.
func (a *Agent) answers(ctx context.Context, m cluster.Member) bool { return a.look(ctx, m) == nil }

// anotherAnswers is one of the other servers that does, by the last looks at them, "" for none.
func (a *Agent) anotherAnswers() string {
	m, _ := a.known.Load().by(func(m cluster.Member) bool { return m.Name != a.settings.Name && !m.Lost && a.reachedNow(m.Name) })
	return m.Name
}

// votesAnswer says whether the servers that vote can decide. They are asked again and again for a while: they may be between two
// of them that order the votes, which takes some seconds.
func (a *Agent) votesAnswer(ctx context.Context) bool {
	ctx, end := context.WithTimeout(ctx, min(askWithin, a.Timing.Lead))
	defer end()
	for {
		once, over := context.WithTimeout(ctx, askWithin/2)
		_, err := a.quorum.Read(once)
		over()
		if err == nil || errors.Is(err, vote.ErrNone) {
			return true
		}
		if pause.For(ctx, stepEvery) != nil {
			return false
		}
	}
}

// votesAlone has the vote go on with this server alone, once its agent has begun again, and the lead taken then.
func (a *Agent) votesAlone(ctx context.Context) error {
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
	if d.Ready == "" || d.Hold || a.missed.Load() < missesOfIt || time.Since(a.saxoAt) < a.Timing.Saxo || time.Since(a.gaveAt) < givesAgain {
		return
	}
	a.mu.Lock()
	theirs := a.reached[d.Ready].Saxo
	a.mu.Unlock()
	if !theirs || a.cannotLead(d.Ready) != "" {
		return
	}
	if a.rules.Yield(now, d.Ready) == nil {
		a.gaveAt = time.Now()
		a.Log.Warn(fmt.Sprintf("This server does not reach Saxo, and %s does: the lead is given to it.", d.Ready))
	}
}

// hears takes in that another server knows of a later lead than the vote gives here. That of this server is over at once, if it
// has one: an operator may have had another lead by force, without what is voted here. The other server says so, or the vote
// does once it answers here, still with the lead of before: this server then has no part any more in what is decided. Two would
// lead otherwise, each by a vote of its own.
func (a *Agent) hears(ctx context.Context, m cluster.Member, said hello) {
	if a.settings.VoteOnly || m.VoteOnly || said.Term <= a.known.Load().Term || a.over.Load() != nil {
		return
	}
	later := &heard{from: m, leader: cmp.Or(said.Leader, m.Name), term: said.Term}
	a.later.Store(later)
	if a.inLoop(ctx, func() { a.rules.Overtaken(said.Term) }) != nil {
		return
	}
	if said.Behind {
		a.isLeftBehind(leftBehindBy(later.leader, later.term))
		return
	}
	if a.quorum == nil || !a.proving.CompareAndSwap(false, true) {
		return // a bucket is read all the time: it gives that lead too
	}
	go func() { // who said so is not kept waiting
		defer a.proving.Store(false)
		fault.Guard(a.Log, "A later lead could not be looked into", func() { a.proves(a.during, later) })
	}()
}

// proves sees whether the servers that vote with this one know of a later lead too, which it was only late to learn of.
func (a *Agent) proves(ctx context.Context, later *heard) {
	limited, end := context.WithTimeout(ctx, askWithin)
	defer end()
	paper, err := a.quorum.Read(limited)
	if err != nil {
		return
	}
	if d, err := paper.Open(a.settings.Cluster, a.settings.Secret); err == nil && d.Term < later.term {
		a.isLeftBehind(leftBehindBy(later.leader, later.term))
	}
}

func leftBehindBy(leader string, term int64) string {
	return fmt.Sprintf("%s was made to lead by force (term %d), without this server. This one has to leave the cluster, and to join it again.", leader, term)
}

// isLeftBehind ends this server's part in what is decided, for as long as it is in this cluster: it votes with nobody any more.
func (a *Agent) isLeftBehind(why string) {
	if !a.over.CompareAndSwap(nil, &why) {
		return
	}
	a.Log.Error(why)
	_ = a.inLoop(a.during, func() { a.settings.Over = why; a.keepsSettings() })
	if a.quorum != nil {
		if err := a.quorum.Close(); err != nil {
			a.Log.Warn(err.Error())
		}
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
		if !a.holdsData(from.Name) {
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

// holdsData says whether a server of the cluster is one that holds WATA's data.
func (a *Agent) holdsData(name string) bool {
	m, is := a.named(name)
	return is && !m.VoteOnly && !m.Lost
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
