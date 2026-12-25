// Package stream follows what Saxo tells, as it happens, of the positions an account holds and of the prices of turbos.
//
// Saxo tells it over a WebSocket, once a subscription has asked for it over the REST API (package saxo): the answer to a
// subscription holds the state of what it is about, its snapshot, then each message says what changed of it. A Stream keeps
// the one up to date with the others, and tells the service after each change. It comes back by itself when the
// connection is lost, and goes on from the last message it read.
package stream

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
)

// Client is what a stream asks of Saxo beside its connection: a saxo.Client.
type Client interface {
	Token(ctx context.Context) (token string, renewed bool, err error)
	Subscribe(ctx context.Context, feed saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error)
	Unsubscribe(ctx context.Context, feed saxo.Feed, contextID, reference string) error
	Authorise(ctx context.Context, contextID, token string) error
}

// Options are what a Stream is made of.
type Options struct {
	Client      Client
	Environment saxo.Environment
	Account     saxo.Account
	Log         *slog.Logger

	RefreshEvery   time.Duration // how often Saxo may tell what changed, at most
	AuthoriseEvery time.Duration // how often Saxo is given the login's token, before the one it has lapses
	// A connection lost is opened again after RetryAfter, twice as long after each time it does not open, and RetryAtMost at
	// most.
	RetryAfter, RetryAtMost time.Duration

	// Positions is told every position the account holds, in the order Saxo first told them, once one of them changed; nil
	// for a stream that does not follow them. What changes while it works is told once it is done, as it is then: it never
	// holds up the reading of the stream, and never works on the prices of before. Its context ends with Run.
	Positions func(ctx context.Context, held []saxo.Position) error
	// Prices is told the prices of a subscription at each change, one call at a time and in order. The stream is not read
	// meanwhile: it must be quick.
	Prices func(ctx context.Context, prices Prices) error
}

// Stream follows Saxo's stream for a service: Run it once, then Stop it.
type Stream struct {
	Options
	log       *slog.Logger
	dial      dialer
	name      func(prefix string) string // a new one
	contextID string                     // the stream's own, kept when it comes back

	stopping sync.Mutex     // held by Stop
	runs     sync.WaitGroup // Run
	tasks    sync.WaitGroup // what Run started, which may outlive it
	changed  chan struct{}  // holds one once the positions changed

	// Run's, and Stop's once Run is over.
	last        *uint64            // the number of the last message read
	positionsAs string             // the reference of the positions' subscription
	subscribed  bool               // this subscription is there
	moved       bool               // the positions changed, and it is not said yet
	reauthorise context.CancelFunc // ends what gives Saxo the token of this connection

	telling turn // of who tells prices: taken before mu

	mu      sync.Mutex
	end     context.CancelFunc // ends Run
	stopped bool
	leaving bool      // Saxo asked for another login
	reading bool      // the connection is read, or was as Run was stopped: how it ends is not said yet
	conn    *Conn     // the last one opened
	heard   time.Time // when a frame last came
	held    told      // the positions
	changes int       // how many times they changed
	wanted  ordered[string, Subscription]
	asking  int // how many are asking for what is wanted
	active  ordered[string, *followed]
	resets  resets
}

// New makes one.
func New(o Options) *Stream {
	s := &Stream{
		Options: o, log: logging.Named(o.Log, "src.saxo_streaming.client"), dial: (&net.Dialer{}).DialContext, name: shortID,
		changed: make(chan struct{}, 1), telling: make(turn, 1),
	}
	return s
}

// shortID is a name nothing else has.
func shortID(prefix string) string {
	random := [6]byte{}
	_, _ = rand.Read(random[:]) // it never fails
	return fmt.Sprintf("%s-%x", prefix, random)
}

// Run follows the stream until it is stopped, or until Saxo asks for another login (_disconnect): what it asked of Saxo is
// then still there, as are its connection and the subscriptions it was making again, until Stop.
func (s *Stream) Run(ctx context.Context) {
	ctx, end := context.WithCancel(ctx)
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		end()
		return
	}
	s.end = end
	s.runs.Add(1)
	s.mu.Unlock()
	defer s.runs.Done()

	if s.Positions != nil {
		ctx, end := context.WithCancel(ctx)
		defer end()
		s.tasks.Go(func() { s.tellPositions(ctx) })
	}
	wait := s.RetryAfter
	for {
		err := fault.Try(func() error {
			if err := s.open(ctx); err != nil {
				return err
			}
			wait = s.RetryAfter
			s.isReading(true)
			return s.receive(ctx)
		})
		if ctx.Err() != nil {
			return
		}
		s.isReading(false)
		s.sayEnd(err)
		if s.isLeaving() {
			return
		}
		s.log.Info("Reconnecting in " + pynum.Fixed(wait.Seconds(), 1) + "s …")
		if pause.For(ctx, wait) != nil {
			return
		}
		wait = min(2*wait, s.RetryAtMost)
	}
}

// sayEnd says why a connection ended, or was not opened. Nothing is said of one Saxo closed as it should.
func (s *Stream) sayEnd(err error) {
	closed := (*Closed)(nil)
	switch {
	case err == nil:
	case !errors.As(err, &closed):
		s.log.Error("Stream error: " + fault.Told(err))
	case !closed.Ordinary():
		s.log.Warn(closed.Error())
	}
}

// Stop ends the stream for good: the subscriptions are removed, then the connection is closed. It may be called again, and
// before Run, never by what the stream tells something.
func (s *Stream) Stop(ctx context.Context) {
	s.stopping.Lock()
	defer s.stopping.Unlock()
	s.mu.Lock()
	s.stopped = true
	following := len(s.active.keys) > 0 // the one being made again among them, which will not be
	if s.end != nil {
		s.end()
	}
	s.mu.Unlock()
	s.runs.Wait()
	s.tasks.Wait()

	s.unsubscribe(ctx, following)
	if s.conn == nil {
		return
	}
	open, end := s.conn.Open(), s.conn.Close()
	if s.reading {
		s.reading = false
		s.sayEnd(end)
	}
	if open {
		s.log.Info("WebSocket closed gracefully.")
	}
}

// Connected says whether a connection to Saxo is open now.
func (s *Stream) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn != nil && s.conn.Open()
}

// LastHeard is when Saxo last said something, be it that nothing happens; zero when it never did.
func (s *Stream) LastHeard() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.heard
}

func (s *Stream) isReading(now bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reading = now
}

func (s *Stream) isLeaving() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.leaving
}

// open opens a connection, and asks for what is to be followed and is not yet. What was asked for before goes on: it is the
// context's, not the connection's.
//
// When a subscription is refused, the connection stays open until another takes its place.
func (s *Stream) open(ctx context.Context) error {
	if s.contextID == "" {
		s.contextID = s.name("ctx")
		if s.Positions != nil {
			s.positionsAs = s.name("pos")
		}
	}
	token, err := s.token(ctx)
	if err != nil {
		return err
	}
	s.log.Info(fmt.Sprintf("Connecting to Saxo WebSocket (contextId=%s) …", s.contextID))
	conn, err := dial(ctx, s.dial, s.Environment, token, s.contextID, s.last)
	if no := (*rejected)(nil); errors.As(err, &no) && no.status == http.StatusUnauthorized {
		s.distrust(token)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	unheard := s.conn != nil && s.last == nil
	s.conn = conn
	s.mu.Unlock()
	s.log.Info("WebSocket connected.")
	if unheard {
		if err := s.leaveAll(ctx); err != nil {
			return err
		}
	}
	if s.Positions != nil && !s.subscribed {
		if err := s.askPositions(ctx); err != nil {
			return err
		}
	}
	if s.lacksPrices() {
		s.sayMoved() // the positions are not kept waiting for the prices
		if err := s.askPrices(ctx); err != nil {
			return err
		}
	}
	if s.reauthorise != nil {
		s.reauthorise()
	}
	ctx, s.reauthorise = context.WithCancel(ctx)
	s.tasks.Go(func() { s.authorise(ctx) })
	return nil
}

// leaveAll ends what is followed, for it to be asked for again. Nothing was read of the connection before this one: Saxo
// cannot be asked to say again what followed the last message read, and what it told of them meanwhile is lost.
func (s *Stream) leaveAll(ctx context.Context) error {
	if s.subscribed {
		s.log.Warn("Nothing was read since the positions were asked for: they are asked for again.")
		if err := s.leavePositions(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn(fmt.Sprintf("Failed to delete old subscription: %v", err))
		}
	}
	s.mu.Lock()
	active := slices.Clone(s.active.keys)
	s.mu.Unlock()
	for _, reference := range active {
		if err := s.leavePrices(ctx, reference); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// distrust tells the login that Saxo refused a token of its own, when it may be told.
func (s *Stream) distrust(token string) {
	if login, may := s.Client.(interface{ Distrust(token string) }); may {
		login.Distrust(token)
	}
}

// errUnfollowed ends a connection over which the positions are no longer told: the next one asks for them.
var errUnfollowed = errors.New("Saxo no longer tells the positions: they are asked for again on another connection")

// receive takes what comes over the connection, until its end or Saxo's word that another login is needed.
func (s *Stream) receive(ctx context.Context) error {
	for {
		if !s.conn.more() {
			s.sayMoved() // and not before: what was read already is newer
		}
		frame, err := s.conn.Next(ctx)
		if err != nil {
			return err
		}
		if s.isLeaving() {
			return nil
		}
		s.mu.Lock()
		s.heard = time.Now()
		s.mu.Unlock()
		if frame.Text {
			s.log.Debug("Text frame: " + pytext.Head(pytext.Decode(frame.Data), 200))
			continue
		}
		if err := fault.Try(func() error { return s.read(ctx, frame.Data) }); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.log.Error("Error parsing WS frame: " + fault.Told(err))
			if s.Positions != nil && !s.subscribed {
				_ = s.conn.Close()
				return errUnfollowed
			}
		}
	}
}

// read takes the messages of a frame, up to the first that cannot be.
func (s *Stream) read(ctx context.Context, frame []byte) error {
	for message, err := range Messages(frame) {
		if err != nil {
			return err
		}
		s.last = &message.ID
		if err := s.take(ctx, message); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stream) take(ctx context.Context, m Message) error {
	switch {
	case strings.HasPrefix(m.Reference, "_"):
		return s.control(ctx, m)
	case m.Reference == s.positionsAs:
		return s.takePositions(m.Payload)
	}
	return s.takePrices(ctx, m)
}

// control takes what Saxo says of the stream itself.
func (s *Stream) control(ctx context.Context, m Message) error {
	said, _ := m.Payload.(*pyjson.Object)
	switch m.Reference {
	case "_heartbeat":
		return s.takeHeartbeat(said)
	case "_resetsubscriptions":
		return s.reset(ctx, said)
	case "_disconnect":
		s.log.Log(ctx, logging.LevelCritical, "Received _disconnect from Saxo — service must re-login.")
		s.mu.Lock()
		s.leaving = true
		s.mu.Unlock()
		return nil
	}
	s.log.Debug("Unknown control message: ref=" + m.Reference)
	return nil
}

// takeHeartbeat takes Saxo's word that a subscription is there although it says nothing.
func (s *Stream) takeHeartbeat(said *pyjson.Object) error {
	if !said.Has("Heartbeats") {
		return nil
	}
	for beat, err := range objectsIn(said.Get("Heartbeats")) {
		if err != nil {
			return err
		}
		reason, of := saidOr(beat, "Reason", ""), saidOr(beat, "OriginatingReferenceId", "")
		if reason == "SubscriptionTemporarilyDisabled" {
			s.log.Warn(fmt.Sprintf("Heartbeat: subscription %s temporarily disabled.", of))
		} else {
			s.log.Debug(fmt.Sprintf("Heartbeat: ref=%s reason=%s", of, reason))
		}
	}
	return nil
}

func saidOr(of *pyjson.Object, name, fallback string) string {
	if !of.Has(name) {
		return fallback
	}
	return pytext.Str(of.Get(name))
}

// reset makes again the subscriptions Saxo says it cannot go on with: those it names, or all of them.
//
// That of the positions is made again here, before anything else is read: its snapshot takes the place of the positions held,
// and a change read before it would be lost under it. Those of the prices are only noted, for a task of their own: each is two
// requests, and one Saxo refuses is waited for up to a minute. Until v0.100.0 they were made here too, and no price was read
// meanwhile, for a minute on 3, 5 and 9 November 2026.
func (s *Stream) reset(ctx context.Context, said *pyjson.Object) error {
	named := said.Get("TargetReferenceIds")
	if s.Positions != nil {
		meant, err := isAbout(named, s.positionsAs)
		if err != nil {
			return err
		}
		if meant {
			s.log.Warn("Resetting position subscription (requested by server).")
			s.sayMoved() // it is not kept waiting for the answers
			if err := s.leavePositions(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn(fmt.Sprintf("Failed to delete old subscription: %v", err))
			}
			if err := s.askPositions(ctx); err != nil {
				return err
			}
		}
	}
	return s.resetPrices(ctx, named)
}

// token is the login's token, as it is now.
func (s *Stream) token(ctx context.Context) (string, error) {
	token, renewed, err := s.Client.Token(ctx)
	if renewed {
		s.log.Info("Updated Saxo streaming REST client with refreshed access token.")
	}
	return token, err
}

// authorise gives Saxo the login's token now and then, for as long as its connection is the stream's: Saxo ends a stream
// whose token has lapsed, twenty minutes after it was given.
func (s *Stream) authorise(ctx context.Context) {
	for pause.For(ctx, s.AuthoriseEvery) == nil && !s.isLeaving() {
		token := ""
		err := fault.Try(func() (err error) {
			if token, err = s.token(ctx); err != nil {
				return err
			}
			return s.Client.Authorise(ctx, s.contextID, token)
		})
		refusal := (*saxo.Refusal)(nil)
		switch {
		case ctx.Err() != nil:
			return
		case err == nil:
			s.log.Info("WebSocket re-authorised successfully.")
		case errors.As(err, &refusal):
			s.log.Warn(fmt.Sprintf("Re-auth returned %d: %s", refusal.Status, pytext.Head(refusal.Body, 200)))
			if refusal.Status == http.StatusUnauthorized {
				s.distrust(token) // for the connection that takes the place of this one, once Saxo ends it
			}
		default:
			s.log.Error("Re-auth failed: " + fault.Told(err))
		}
	}
}

// unsubscribe ends the stream's subscriptions, those to prices when there are, as far as Saxo lets it.
func (s *Stream) unsubscribe(ctx context.Context, following bool) {
	s.mu.Lock()
	s.resets = resets{}
	s.mu.Unlock()
	if following {
		if err := s.leave(ctx, saxo.InfoPriceFeed, ""); err != nil {
			s.log.Warn(fmt.Sprintf("Failed to clean up info price subscriptions: %v", err))
		} else {
			s.log.Info(fmt.Sprintf("InfoPrice subscriptions for context %s removed.", s.contextID))
		}
		s.mu.Lock()
		s.active = ordered[string, *followed]{}
		s.mu.Unlock()
	}
	if s.subscribed {
		if err := s.leave(ctx, saxo.PositionFeed, ""); err != nil {
			s.log.Warn(fmt.Sprintf("Failed to clean up position subscriptions: %v", err))
			return
		}
		s.log.Info(fmt.Sprintf("Position subscriptions for context %s removed.", s.contextID))
		s.subscribed = false
	}
}

// leave ends a subscription, or all of the stream's to a feed when the reference is "", with a token Saxo takes.
func (s *Stream) leave(ctx context.Context, feed saxo.Feed, reference string) error {
	if _, err := s.token(ctx); err != nil {
		return err
	}
	return s.Client.Unsubscribe(ctx, feed, s.contextID, reference)
}

// ask asks for a subscription, and gives what Saxo answers.
func (s *Stream) ask(ctx context.Context, feed saxo.Feed, reference string, arguments *pyjson.Object) (*pyjson.Object, error) {
	if _, err := s.token(ctx); err != nil {
		return nil, err
	}
	return s.Client.Subscribe(ctx, feed, pyjson.Obj(
		"Arguments", arguments,
		"ContextId", s.contextID,
		"ReferenceId", reference,
		"RefreshRate", s.RefreshEvery.Milliseconds(),
		"Format", "application/json",
	))
}

// turn is held by one goroutine at a time, whose wait ends with its context.
type turn chan struct{}

func (t turn) take(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case t <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t turn) give() { <-t }
