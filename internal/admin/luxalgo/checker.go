package luxalgo

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

const (
	checksAnHour = 20
	// Slugs waiting at most, and asked at once.
	queuedMost = 200
	askedMost  = 50
	// How long a check waits when the studies are busy, or LuxAlgo did not answer, before it is tried again.
	retryAfter = time.Minute
	idleFor    = 5 * time.Second
)

// Studies run one Pine study at a time.
type Studies interface {
	Busy() bool
	Study(ctx context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error)
}

// RuleChecks keep what reading a source says of it as a signal rule.
type RuleChecks interface {
	Noticed(about *pyjson.Object, text string, libraries []rulecheck.Library, static *pyjson.Object)
}

// sources give an indicator's whole source.
type sources interface {
	Source(ctx context.Context, slug string) (*pyjson.Object, error)
}

// Checker checks the indicators asked, one at a time, while no study runs and the hour has room.
type Checker struct {
	Store   *Store
	LuxAlgo sources
	Studies Studies // nil where the admin has none
	Rules   RuleChecks
	Log     *slog.Logger

	pinets func() *string // the PineTS a check would run on now; nil when it cannot be told, which keeps every entry
	now    func() float64
	pause  func(context.Context, time.Duration) error
	wake   chan struct{}

	mu       sync.Mutex
	queue    []string
	done     []float64 // when the checks of the hour were made
	checking string
}

// NewChecker checks with the runner at this path.
func NewChecker(store *Store, luxalgo *Client, studies Studies, rules RuleChecks, runner string, log *slog.Logger) *Checker {
	pinets := &runnerPineTS{path: runner}
	return &Checker{Store: store, LuxAlgo: luxalgo, Studies: studies, Rules: rules, Log: log, pinets: pinets.read,
		now: luxalgo.now, pause: pause.For, wake: make(chan struct{}, 1)}
}

// Available says whether checks can be made: they are Pine studies.
func (c *Checker) Available() bool { return c.Studies != nil }

func (c *Checker) woken() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// add puts a slug in the queue when it is neither there nor being checked, and there is room. The lock is held.
func (c *Checker) add(slug string) bool {
	if slices.Contains(c.queue, slug) || slug == c.checking || len(c.queue) >= queuedMost {
		return false
	}
	c.queue = append(c.queue, slug)
	return true
}

// Ask puts slugs in the queue, each once. Its answer is where they stand then: the lock keeps them from being taken before.
func (c *Checker) Ask(slugs []string) (*pyjson.Object, error) {
	if !c.Available() {
		return nil, refuse.NotPossiblef("The checks need the Pine studies, which this admin does not run")
	}
	var asked []string
	for _, slug := range slugs {
		if Slug(slug) && !slices.Contains(asked, slug) && len(asked) < askedMost {
			asked = append(asked, slug)
		}
	}
	added := 0
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, slug := range asked {
		if c.add(slug) {
			added++
		}
	}
	c.woken()
	return c.state().Set("added", added), nil
}

// Noticed takes a source the admin read whole elsewhere: it is checked when it is not as kept.
func (c *Checker) Noticed(slug, source string) error {
	if !c.Available() || !Slug(slug) {
		return nil
	}
	if c.Rules != nil {
		// Its rule check, from the source alone: made at once when it has none (no study, no call to LuxAlgo).
		c.Rules.Noticed(pyjson.Obj("luxalgo", slug), source, nil, nil)
	}
	kept, err := c.kept(slug, source)
	if err != nil || kept {
		return err
	}
	c.mu.Lock()
	added := c.add(slug)
	c.mu.Unlock()
	if added {
		c.woken()
	}
	return nil
}

// kept says whether this source's check is kept already, made on the PineTS a check would run on now.
func (c *Checker) kept(slug, source string) (bool, error) {
	entry, err := c.Store.Get(slug)
	if err != nil || entry.Len() == 0 || entry.Get("sha256") != sha256Of(source) {
		return false, err
	}
	now := c.pinets()
	return now == nil || entry.Get("pinets") == *now, nil
}

// SignedIn asks again for the sources found cut: they are given whole now.
func (c *Checker) SignedIn() error {
	if !c.Available() {
		return nil
	}
	all, err := c.Store.All()
	if err != nil {
		return err
	}
	c.mu.Lock()
	for slug, one := range all.All() {
		if entry, _ := one.(*pyjson.Object); entry.Get("state") == cut && !slices.Contains(c.queue, slug) && len(c.queue) < queuedMost {
			c.queue = append(c.queue, slug)
		}
	}
	c.mu.Unlock()
	c.woken()
	return nil
}

// thisHour is how many checks were made in the last one. The lock is held.
func (c *Checker) thisHour() int {
	hourAgo := c.now() - 3600
	for len(c.done) > 0 && c.done[0] <= hourAgo {
		c.done = c.done[1:]
	}
	return len(c.done)
}

// State is what the pages say of the checks.
func (c *Checker) State() *pyjson.Object {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state()
}

func (c *Checker) state() *pyjson.Object {
	queued := []any{}
	for _, slug := range c.queue {
		queued = append(queued, slug)
	}
	var checking any
	if c.checking != "" {
		checking = c.checking
	}
	return pyjson.Obj("available", c.Available(), "queued", queued, "checking", checking,
		"this_hour", c.thisHour(), "an_hour", checksAnHour)
}

// check checks one indicator now: its entry is kept, and made says whether there was anything to do.
func (c *Checker) check(ctx context.Context, slug string) (made bool, err error) {
	found, err := c.LuxAlgo.Source(ctx, slug)
	var said *Refusal
	switch {
	case errors.As(err, &said) && said.Unknown:
		return false, nil
	case said != nil:
		if !strings.Contains(said.Words, "sign in") {
			return false, err
		}
		return true, c.Store.Record(cutEntry(slug, pytext.Head(said.Words, 300), c.now()))
	case err != nil:
		return false, err
	}
	source := found.Text("source")
	if kept, err := c.kept(slug, source); err != nil || kept {
		return false, err
	}
	name := found.Get("name")
	if !pyjson.Truthy(name) {
		name = slug
	}
	checked, err := c.Studies.Study(ctx, "check", pyjson.Obj("source", source, "name", name))
	if err != nil {
		return false, err
	}
	if static, is := checked.Get("rule_check").(*pyjson.Object); is && static.Len() > 0 && c.Rules != nil {
		c.Rules.Noticed(pyjson.Obj("luxalgo", slug), source, nil, static)
	}
	return true, c.Store.Record(entryOf(found, checked, c.now()))
}

// next takes the slug to check now; "" with how long to wait, or none when the queue is empty.
func (c *Checker) next() (string, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch busy := c.Studies.Busy(); {
	case len(c.queue) == 0:
		return "", 0
	case busy:
		return "", idleFor
	case c.thisHour() >= checksAnHour:
		return "", retryAfter
	}
	slug := c.queue[0]
	c.queue, c.checking = c.queue[1:], slug
	return slug, 0
}

// Run checks what is queued until ctx ends.
func (c *Checker) Run(ctx context.Context) {
	for ctx.Err() == nil {
		slug, wait := c.next()
		switch {
		case slug != "":
			c.one(ctx, slug)
		case wait > 0:
			_ = c.pause(ctx, wait)
		default:
			select {
			case <-ctx.Done():
			case <-c.wake:
			}
		}
	}
}

func (c *Checker) one(ctx context.Context, slug string) {
	// It is said to be checked until the wait after it is over, as Python says it.
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.checking = ""
	}()
	made, err := c.check(ctx, slug)
	var said *Refusal
	waits := errors.As(err, &said) || refuse.Is(err, refuse.NotPossible)
	c.mu.Lock()
	switch {
	case err == nil && made:
		c.done = append(c.done, c.now())
	case waits:
		// The studies busy or out of room, or LuxAlgo not answering: tried again later.
		if !slices.Contains(c.queue, slug) {
			c.queue = append(c.queue, slug)
		}
	}
	c.mu.Unlock()
	switch {
	case waits:
		c.Log.Info("The check of LuxAlgo's " + slug + " waits: " + err.Error())
		_ = c.pause(ctx, retryAfter)
	case err != nil && ctx.Err() == nil:
		c.Log.Error("The check of LuxAlgo's "+slug+" failed", "error", err)
	}
}
