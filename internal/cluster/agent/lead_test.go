package agent

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/mirror"
	"github.com/IOITI/wata/internal/cluster/vote"
)

// way is one server's own way to the vote.
type way struct {
	*sheet
	broken atomic.Bool
	hangs  atomic.Bool // the next write alone
}

func (w *way) Read(ctx context.Context) (cluster.Paper, error) {
	if w.broken.Load() {
		return cluster.Paper{}, errors.New("The bucket does not answer: no route to host.")
	}
	return w.sheet.Read(ctx)
}

func (w *way) Replace(ctx context.Context, expected int64, p cluster.Paper) (cluster.Paper, error) {
	if w.broken.Load() {
		return cluster.Paper{}, errors.New("The bucket does not answer: no route to host.")
	}
	if w.hangs.CompareAndSwap(true, false) {
		<-ctx.Done()
		return cluster.Paper{}, ctx.Err()
	}
	return w.sheet.Replace(ctx, expected, p)
}

// A leader lets the lead go before the other one has it. To one that cannot learn that it leads, it is not given, by order or
// for Saxo; and what the programs wrote last goes with it.
func TestTheLeadIsGivenToAServerThatCanTakeItAlone(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	here, there := &way{sheet: bucket}, &way{sheet: bucket}
	a.creates(ByBucket)
	a.keepsFile("etc/config.json", "{}")
	a.run(here, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(there, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })

	there.broken.Store(true)
	until(t, "srv1 knows that srv2 does not reach the vote", func() bool {
		own := a.state().Reached["srv2"].Own
		return own != nil && own.Vote.Error != ""
	})
	if err := a.tell("/give", named{"srv2"}, nil); err == nil || !strings.Contains(err.Error(), "would not learn that it leads") {
		t.Errorf("%v", err)
	}
	a.noSaxo.Store(true)
	always(t, "srv1 goes on", 2*swift.Saxo, a.acts)
	a.noSaxo.Store(false)
	there.broken.Store(false)

	// A program that ends as the lead goes writes for a moment more.
	until(t, "the lead is given", func() bool { return a.tell("/give", named{"srv2"}, nil) == nil })
	until(t, "srv1's programs are told", func() bool { return !a.acts() })
	time.Sleep(swift.Lead / 10)
	a.keepsFile("etc/config.json", `{"last": "change"}`)
	until(t, "srv2 leads", b.acts)
	if last := b.file("etc/config.json"); last != `{"last": "change"}` {
		t.Errorf("srv2 leads with %q", last)
	}
}

// One write without an answer, just as the server that waits ends, is no reason to stop.
func TestAWriteWithoutAnAnswerIsSentAgainInTime(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	vote := &way{sheet: bucket}
	a.creates(ByBucket)
	a.run(vote, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	vote.hangs.Store(true)
	data.stops("srv2")
	b.stop()
	always(t, "srv1 goes on", 2*swift.Lead, a.acts)
	if vote.hangs.Load() || a.state().Ready != "" {
		t.Error("no write was left without an answer")
	}
}

// 20 seconds, and four looks: with the times WATA runs with.
func TestALeaderGivesTheLeadAfterTwentySecondsWithoutSaxo(t *testing.T) {
	t.Parallel()
	now := time.Hour
	r := cluster.New("a", now, cluster.Usual, func() string { return "w" })
	key := strings.Repeat("0", 63)
	d := cluster.Document{Cluster: "c", Serial: 4, Term: 1, Leader: "a", Writer: "a", Write: "other", Members: []cluster.Member{{Name: "a", Address: "a:1", Key: key + "a"}, {Name: "b", Address: "b:1", Key: key + "b"}}}
	r.Saw(now, d)
	o := r.Next(cluster.Sight{Now: now, Primary: true, Online: true, Follower: "b", Waits: "b"})
	d.Serial, d.Ready, d.Write = 5, "b", o.Write.Document.Write
	r.Saw(now, d)
	a := &Agent{Options: Options{Timing: cluster.Usual}, settings: Settings{Name: "a"}, rules: r}
	a.known.Store(&knows{members: d.Members, leader: "a", ready: "b"})
	well := &Own{Online: true, At: time.Now(), Vote: Vote{At: time.Now()}}
	a.lately.Store(well)
	a.reached = map[string]Reached{"b": {At: time.Now(), Saxo: true, Own: well}}
	a.Log = silent()
	given := func(since time.Duration, looks int64) bool {
		a.saxoAt, a.gaveAt = time.Now().Add(-since), time.Time{}
		a.missed.Store(looks)
		a.givesForSaxo(now)
		return !a.gaveAt.IsZero()
	}
	switch {
	case !r.Leading(now):
		t.Fatal("the lead it is about is none")
	case given(19*time.Second, 9):
		t.Error("given after 19 seconds")
	case given(time.Minute, missesOfIt-1):
		t.Error("given for fewer looks than it takes")
	case !given(21*time.Second, missesOfIt):
		t.Error("not given after 21 seconds")
	}
}

// The one that led last is not told that it leads: nobody does, and the operator would leave it so.
func TestWhatTheOneThatLedLastSaysWhenItIsAskedToLead(t *testing.T) {
	t.Parallel()
	for _, one := range []struct {
		change func(a *Agent)
		why    string
	}{
		{func(a *Agent) { a.leading.Store(true) }, "the leader already"},
		{func(*Agent) {}, "led last: it leads again by itself, once the bucket"},
		{func(a *Agent) { a.quorum = &vote.Quorum{} }, "once enough of the servers that vote answer it, and its database does. If the others are off"},
		{func(a *Agent) { a.quorum = &vote.Quorum{}; a.apart.Store(true) }, "it leads by such an order only"},
		{func(a *Agent) { a.over.Store(new("srv2 was made to lead by force.")) }, "srv2 was made to lead by force."},
		{func(a *Agent) { a.known.Store(&knows{}) }, "does not know who leads"},
	} {
		a := &Agent{settings: Settings{Name: "srv1"}}
		a.known.Store(&knows{leader: "srv1", members: []cluster.Member{{Name: "srv1"}}})
		one.change(a)
		if err := a.asksTheLead(t.Context()); err == nil || !strings.Contains(err.Error(), one.why) {
			t.Errorf("%v, not %q", err, one.why)
		}
	}
}

// A server that is set up anew comes back under its name with another key. The key of before is asked too, for as long as it is
// written down: that nobody answers to it says nothing of the server that has the name now.
func TestTheSilenceOfAServerThatWasReplacedIsNotThatOfTheOneInItsPlace(t *testing.T) {
	t.Parallel()
	key, err := link.KeyIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	nobody := func(key string) cluster.Member { // is there
		return cluster.Member{Name: "srv3", Address: "127.0.0.1:1", Key: strings.Repeat(key, 64)}
	}
	a := &Agent{settings: Settings{Name: "srv1"}, key: key, clients: map[string]*http.Client{}, reached: map[string]Reached{"srv3": {At: time.Now()}}}
	a.known.Store(&knows{members: []cluster.Member{nobody("2")}, behind: []cluster.Member{nobody("1")}})
	if a.answers(t.Context(), nobody("1")) || a.reached["srv3"].Error != "" {
		t.Errorf("the one of before does not answer, and the one of now is taken for silent: %+v", a.reached)
	}
	if a.answers(t.Context(), nobody("2")) || a.reached["srv3"].Error == "" {
		t.Errorf("the one of now does not answer, and that is not known: %+v", a.reached)
	}
}

// Nothing is given to a server that never held all of the files, or not lately, nor by one that the vote does not answer.
func TestWhyTheLeadCannotBeGivenNow(t *testing.T) {
	t.Parallel()
	whole := map[string]Files{}
	for _, one := range mirror.Sets {
		whole[one.Name] = Files{At: time.Now()}
	}
	partly := map[string]Files{mirror.Sets[0].Name: {At: time.Now()}, mirror.Sets[1].Name: {Error: "no space left on device"}}
	of := func(settings, history time.Duration) func(*Own) {
		return func(o *Own) {
			o.Files = map[string]Files{"settings": {At: o.At.Add(-settings)}, "history": {At: o.At.Add(-history), Error: "no space left on device"}}
		}
	}
	own := func(change func(o *Own)) *Own {
		o := &Own{Online: true, At: time.Now(), Vote: Vote{At: time.Now()}, Files: whole}
		if change != nil {
			change(o)
		}
		return o
	}
	for _, one := range []struct {
		here, there *Own
		seen        time.Time
		why         string
	}{
		{own(nil), own(nil), time.Now(), ""},
		{own(func(o *Own) { o.Vote.Error = "x" }), own(nil), time.Now(), "The vote does not answer this server"},
		{own(func(o *Own) { o.Vote.At = time.Now().Add(-time.Minute) }), own(nil), time.Now(), "The vote does not answer this server"},
		{own(nil), own(nil), time.Now().Add(-time.Minute), "b does not answer"},
		{own(nil), nil, time.Now(), "b does not answer"},
		{own(nil), own(func(o *Own) { o.Vote.Error = "x" }), time.Now(), "The vote does not answer b"},
		{own(nil), own(func(o *Own) { o.Vote.At = time.Now().Add(-time.Minute) }), time.Now(), "The vote does not answer b"},
		{own(nil), own(func(o *Own) { o.Online = false }), time.Now(), "b does not reach the internet"},
		{own(nil), own(func(o *Own) { o.Files = partly }), time.Now(), "(history): the lead can be given to it once it has. Now: no space left on device"},
		{own(nil), own(of(29*time.Second, 9*time.Minute)), time.Now(), ""},
		{own(nil), own(of(31*time.Second, time.Second)), time.Now(), "b has WATA's files (settings) as they were at "},
		{own(nil), own(of(time.Second, 11*time.Minute)), time.Now(), "once it has those of now. Now: no space left on device"},
	} {
		a := &Agent{Options: Options{Timing: cluster.Usual}, reached: map[string]Reached{"b": {At: one.seen, Own: one.there}}}
		a.lately.Store(one.here)
		why := a.cannotLead("b")
		if why == "" {
			why = a.lacksFiles("b")
		}
		if (why == "") != (one.why == "") || !strings.Contains(why, one.why) {
			t.Errorf("%q, not %q", why, one.why)
		}
	}
}
