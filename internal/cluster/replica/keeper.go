// Package replica has the PostgreSQL of a server be what the cluster's rules want: the database, which waits for the copy that
// may take over; or a copy of the leader's.
//
// The rules' orders are states, and so is what this does with them: at each turn it looks at what there is, and does the next
// step to what is wanted. Nothing it knows is lost with it but what it looks at again.
package replica

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pause"
)

// Machine runs PostgreSQL and its programs.
type Machine interface {
	Running(ctx context.Context) (bool, error)
	Start(ctx context.Context) error
	// Stop stops it in order: what it wrote is on the disk, and sent to its copies.
	Stop(ctx context.Context) error
	// Copy makes a copy of the database that Link leads to, into a folder that is not there yet. The leader keeps under slot what
	// it writes meanwhile.
	Copy(ctx context.Context, into, slot string) error
}

// Place is where a server's PostgreSQL is.
type Place struct {
	Data   string // its folder
	Socket string // the folder of its own socket
	Link   string // the folder of the socket that leads to the leader
	Inside string // the same, as PostgreSQL sees it
	User   string
}

// Others is how the other servers are reached, by name.
type Others struct {
	Dial     func(ctx context.Context, name string) (net.Conn, error) // to its Lets
	Received func(ctx context.Context, name string) (string, error)   // its Received
}

// Copies is what is known of the database by now.
type Copies struct {
	Primary, Cut    bool
	Follower, Waits string
	Silent          bool
	Released        bool
	Behind          map[string]int64 // bytes, by server that copies from this one
	Doing           string           // what takes long, "" for nothing
}

const (
	turnEvery    = 200 * time.Millisecond
	answerWithin = time.Second
	stopWithin   = 50 * time.Second
	startsWithin = 60 * time.Second

	quietFor   = 2 * time.Second  // a copy that said nothing for so long is not in step
	mostBehind = 16 << 20         // bytes, as one that is this much behind
	silentFor  = 2 * time.Second  // a database that answered nothing for so long does not
	endWithin  = 3 * time.Second  // what the programs have to end, once they no longer lead
	stuckFor   = 20 * time.Second // a copy that receives nothing for so long, from a leader that is there, is made again
	deadFor    = 60 * time.Second // and one that does not even start
	proofs     = 20
)

// Keeper is what keeps one server's database.
type Keeper struct {
	Place
	name    string
	machine Machine
	others  Others
	log     *slog.Logger
	way     passage

	mu     sync.Mutex
	copies Copies
	wanted *wanted

	// What follows is the turns' alone.
	db        *pgx.Conn
	facts     Copies
	answered  time.Time
	started   string // when the database that was last looked at had started
	unread    bool   // its settings were written, and may not have been read since
	proven    string // the server that its writes are known to wait for
	replies   map[string]reply
	releasing time.Time
	stopped   *control
	well      time.Time // when the copy last received, or could not have
	replayed  string
	job       *job
	nextCopy  time.Time
	failures  int
	said      map[string]string
}

type wanted struct {
	cluster.Orders
	others []string
}

type reply struct {
	text string
	at   time.Time
}

// job is a copy being made.
type job struct {
	from string
	end  context.CancelFunc
	done chan error
}

// New is the keeper of a server's database.
func New(name string, at Place, machine Machine, others Others, log *slog.Logger) *Keeper {
	now := time.Now()
	k := &Keeper{Place: at, name: name, machine: machine, others: others, log: log, replies: map[string]reply{}, said: map[string]string{}, unread: true, well: now, answered: now}
	k.way = passage{dial: others.Dial, open: map[net.Conn]bool{}}
	k.facts.Primary = exists(at.Data) && !isCopy(at.Data)
	k.copies = k.facts
	return k
}

// Look is what is known by now. It waits for nothing.
func (k *Keeper) Look() Copies {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.copies
}

// Carry says what is wanted, and who else holds the data. It waits for nothing.
func (k *Keeper) Carry(o cluster.Orders, others []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.wanted = &wanted{o, others}
	if o.Cut || o.Follow == "" {
		k.way.leads("") // at once: what is cut confirms nothing more
	}
}

// Run keeps the database until ctx is over. The database itself goes on.
func (k *Keeper) Run(ctx context.Context) error {
	socket, err := listens(ctx, k.Link)
	if err != nil {
		return fmt.Errorf("The copies' socket cannot be opened: %w", err)
	}
	defer socket.Close()
	go k.way.serve(ctx, socket)
	defer k.way.leads("")
	defer k.closes()
	defer k.abandons()
	for {
		fault.Guard(k.log, "A turn of the database's keeper failed", func() { k.turn(ctx) })
		if pause.For(ctx, turnEvery) != nil {
			return nil
		}
	}
}

func (k *Keeper) closes() {
	if k.db != nil {
		ctx, end := context.WithTimeout(context.Background(), answerWithin)
		defer end()
		_ = k.db.Close(ctx)
		k.db = nil
	}
}

func (k *Keeper) turn(ctx context.Context) {
	k.mu.Lock()
	w := k.wanted
	k.mu.Unlock()
	k.looks(ctx)
	k.shows()
	if w == nil {
		return // nothing is known of the cluster yet: what is there is left as it is
	}
	k.say("keep", fault.Try(func() error { return k.step(ctx, *w) }))
	k.shows()
}

func (k *Keeper) shows() {
	k.facts.Silent = time.Since(k.answered) > silentFor
	k.mu.Lock()
	defer k.mu.Unlock()
	k.copies = k.facts
}

// say logs a trouble once, and that it is over.
func (k *Keeper) say(about string, err error) {
	words := ""
	if err != nil {
		words = err.Error()
	}
	if before := k.said[about]; before != words {
		if words != "" {
			k.log.Warn("The database: " + words)
		} else {
			k.log.Info("The database: over: " + before)
		}
	}
	k.said[about] = words
}

// step does what is next to what is wanted.
func (k *Keeper) step(ctx context.Context, w wanted) error {
	if k.job != nil && k.job.from != w.Follow {
		k.abandons()
	}
	if !w.Release {
		k.releasing, k.stopped, k.facts.Released = time.Time{}, nil, false
	}
	if !w.Cut {
		k.facts.Cut = false
	}
	switch {
	case w.Follow != "":
		return k.follows(ctx, w.Follow)
	case w.Release:
		return k.releases(ctx, w.WaitFor)
	case w.Cut:
		// Nothing comes through any more. A copy that does not answer could not become the database.
		k.facts.Cut = !k.facts.Primary && time.Since(k.answered) < silentFor
		return nil
	case w.Promote && !k.facts.Primary:
		return k.becomes(ctx)
	case !k.facts.Primary:
		return nil
	}
	return k.leads(ctx, w)
}

// leads is the database that is written to.
func (k *Keeper) leads(ctx context.Context, w wanted) error {
	if err := os.Remove(k.beside("given")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err // started again, it is no longer what the next leader holds
	}
	waits := waitsIn(k.Data)
	if !w.KeepWaits {
		waits = w.WaitFor
	}
	changed, err := k.settings(waits).set(k.Data)
	if err != nil {
		return err
	}
	if changed {
		k.proven, k.facts.Waits = "", ""
	}
	if k.db == nil {
		k.unread = k.unread || changed
		return k.starts(ctx)
	}
	if err := k.reads(ctx, changed); err != nil {
		return err
	}
	if err := k.slots(ctx, w.others); err != nil {
		return err
	}
	k.facts.Waits = k.proven
	if waits != "" && k.proven != waits && slices.Contains(k.streaming(), waits) {
		if k.proves(ctx, waits) {
			k.proven, k.facts.Waits = waits, waits
		}
	}
	return nil
}

func (k *Keeper) settings(waits string) settings {
	return settings{name: k.name, link: k.Inside, user: k.User, waits: waits}
}

// reads has the database read its settings again, once it answers.
func (k *Keeper) reads(ctx context.Context, changed bool) error {
	if k.unread = k.unread || changed; !k.unread {
		return nil
	}
	_, err := k.ask(ctx, "SELECT pg_reload_conf()::text")
	k.unread = err != nil
	return err
}

func (k *Keeper) starts(ctx context.Context) error {
	runs, err := k.machine.Running(ctx)
	if err != nil || runs {
		return err
	}
	k.log.Info("The database: starting.")
	return k.machine.Start(ctx)
}

// becomes makes the copy the database.
func (k *Keeper) becomes(ctx context.Context) error {
	if _, err := k.settings("").set(k.Data); err != nil {
		return err
	}
	if k.db == nil {
		return k.starts(ctx)
	}
	k.log.Info("The database: this server's copy becomes the database.")
	if err := k.reads(ctx, true); err != nil {
		return err
	}
	done, err := k.askWithin(ctx, startsWithin, "SELECT pg_promote(true, 45)::text")
	if err == nil && done != "true" {
		err = errors.New("the copy did not become the database in 45 s, which is tried again.")
	}
	if err != nil {
		return err
	}
	k.looks(ctx)
	return nil
}

// releases stops the database, and sees that the server that is to lead has all of it.
func (k *Keeper) releases(ctx context.Context, to string) error {
	if k.releasing.IsZero() {
		k.releasing = time.Now()
	}
	if time.Since(k.releasing) < endWithin {
		return nil // what the programs of this server have in hand is still being written
	}
	if k.stopped == nil {
		k.closes()
		limited, end := context.WithTimeout(ctx, stopWithin)
		defer end()
		k.log.Info("The database: stopping, for another server to lead.")
		if err := k.machine.Stop(limited); err != nil {
			return err
		}
		c, err := controlOf(k.Data)
		if err == nil && !c.Clean {
			err = errors.New("it did not stop in order.")
		}
		if err != nil {
			return err
		}
		k.stopped, k.proven, k.facts.Waits = &c, "", ""
	}
	limited, end := context.WithTimeout(ctx, answerWithin)
	defer end()
	text, err := k.others.Received(limited, to)
	if err != nil {
		return err
	}
	at, err := readPosition(text)
	if err != nil {
		return err
	}
	if at < k.stopped.all() {
		return fmt.Errorf("%s has not received everything yet (%s, %s is wanted).", to, at, k.stopped.all())
	}
	if err := k.gave(*k.stopped); err != nil {
		return err
	}
	k.facts.Released = true
	return nil
}

// follows is a copy of the leader's database.
func (k *Keeper) follows(ctx context.Context, leader string) error {
	k.way.leads(leader)
	if k.job != nil {
		return k.finishes(ctx)
	}
	if !exists(k.Data) && exists(k.beside("whole")) {
		return k.swaps(ctx) // it was ended in the middle of it
	}
	if !exists(k.Data) {
		return k.copiesFrom(leader, "this server has no data")
	}
	if !isCopy(k.Data) {
		if !k.mayFollow() {
			return k.copiesFrom(leader, "its data may hold what the leader never had")
		}
		if err := k.copyOf(k.Data); err != nil {
			return err
		}
		k.well, k.answered = time.Now(), time.Now()
		k.facts.Primary = false
		k.log.Info(fmt.Sprintf("The database: it follows %s as it is.", leader))
		return errors.Join(os.Remove(k.beside("given")), k.starts(ctx))
	}
	changed, err := k.settings("").set(k.Data)
	if err != nil {
		return err
	}
	k.unread = k.unread || changed
	if k.db == nil {
		if time.Since(k.answered) > deadFor && k.isThere(ctx, leader) {
			return k.copiesFrom(leader, "the copy does not start")
		}
		return k.starts(ctx)
	}
	if err := k.reads(ctx, changed); err != nil {
		return err
	}
	// What a former leader kept for others would fill the disk.
	if _, err := k.ask(ctx, "SELECT count(pg_drop_replication_slot(slot_name))::text FROM pg_replication_slots WHERE NOT active"); err != nil {
		return err
	}
	said, err := k.ask(ctx, "SELECT coalesce((SELECT status FROM pg_stat_wal_receiver), '') || ' ' || coalesce(pg_last_wal_replay_lsn()::text, '')")
	if err != nil {
		return err
	}
	if said != k.replayed || len(said) > 9 && said[:9] == "streaming" {
		k.replayed, k.well, k.failures = said, time.Now(), 0
	}
	if time.Since(k.well) > stuckFor {
		if !k.isThere(ctx, leader) {
			k.well = time.Now()
			return nil
		}
		return k.copiesFrom(leader, "the copy receives nothing from a leader that is there")
	}
	return nil
}

// isThere says whether the leader's database can be copied now.
func (k *Keeper) isThere(ctx context.Context, leader string) bool {
	limited, end := context.WithTimeout(ctx, 3*answerWithin)
	defer end()
	c, err := k.others.Dial(limited, leader)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * answerWithin))
	if _, err := c.Write(starting("user", k.User, "replication", "true")); err != nil {
		return false
	}
	first := make([]byte, 1)
	_, err = c.Read(first)
	return err == nil && first[0] == 'R' // PostgreSQL let it in
}

func (k *Keeper) copyOf(data string) error {
	if _, err := k.settings("").set(data); err != nil {
		return err
	}
	return put(data, signalFile, "")
}

// copiesFrom begins a copy beside what there is, which is put in its place once it is whole.
func (k *Keeper) copiesFrom(leader, why string) error {
	if time.Now().Before(k.nextCopy) {
		return nil
	}
	into := k.beside("new")
	if err := errors.Join(os.RemoveAll(into), os.RemoveAll(k.beside("whole"))); err != nil {
		return err
	}
	k.log.Info(fmt.Sprintf("The database: copied again from %s: %s.", leader, why))
	k.facts.Doing = "copying the database of " + leader
	ctx, end := context.WithCancel(context.Background())
	k.job = &job{from: leader, end: end, done: make(chan error, 1)}
	go func(done chan error) {
		done <- fault.Try(func() error { return k.machine.Copy(ctx, into, slot(k.name)) })
	}(k.job.done)
	return nil
}

func (k *Keeper) abandons() {
	if k.job == nil {
		return
	}
	k.job.end()
	<-k.job.done //nolint:errcheck // cut short: what it says is of no use
	k.job, k.facts.Doing = nil, ""
}

func (k *Keeper) finishes(ctx context.Context) error {
	select {
	case err := <-k.job.done:
		k.job.end()
		k.job, k.facts.Doing = nil, ""
		if err != nil {
			k.failures++
			k.nextCopy = time.Now().Add(min(time.Duration(k.failures)*5*time.Second, 5*time.Minute))
			return fmt.Errorf("the copy failed, and is tried again: %w", err)
		}
	default:
		return nil
	}
	if err := k.copyOf(k.beside("new")); err != nil {
		return err
	}
	if err := os.Rename(k.beside("new"), k.beside("whole")); err != nil {
		return err
	}
	return k.swaps(ctx)
}

// swaps puts the whole copy in the place of the data.
func (k *Keeper) swaps(ctx context.Context) error {
	k.closes()
	limited, end := context.WithTimeout(ctx, stopWithin)
	defer end()
	if err := k.machine.Stop(limited); err != nil {
		return err
	}
	if err := k.setAside(time.Now()); err != nil {
		return err
	}
	if err := os.Rename(k.beside("whole"), k.Data); err != nil {
		return err
	}
	k.facts.Primary, k.well, k.answered = false, time.Now(), time.Now()
	_ = os.RemoveAll(k.beside("old"))
	k.log.Info("The database: the copy is whole.")
	return k.machine.Start(ctx)
}
