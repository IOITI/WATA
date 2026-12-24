package stream

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
)

// event is something that happens in a stream's life: when, in milliseconds since it began, and what.
type event struct {
	at         int64
	what, data string
}

func (e *event) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&e.at, &e.what, &e.data})
}

func (e event) String() string {
	return strings.TrimSpace(fmt.Sprintf("%d ms: %s %s", e.at, e.what, e.data))
}

// connection is one made to Saxo: what it does of it, and what it hears there.
type connection struct {
	At      int64   `json:"at"`
	Opens   string  `json:"opens"` // yes, or how it does not
	After   int64   `json:"after"`
	Address string  `json:"address"`
	Then    []event `json:"then"`
	Pongs   []int64 `json:"pongs"` // how long each sign of life takes
	Heard   []event `json:"heard"`
}

// work is something that takes a while, and may fail: what Saxo answers, what the service does once told.
type work struct {
	Takes int64  `json:"takes"`
	Error string `json:"error"`
	used  bool   // it was done again
}

func (w work) done(ctx context.Context) error {
	if err := pause.For(ctx, milliseconds(w.Takes)); err != nil {
		return err
	}
	if w.Error != "" {
		return errors.New(w.Error)
	}
	return nil
}

// asked is a request to Saxo's REST API, with its answer.
type asked struct {
	At     int64  `json:"at"`
	Asked  string `json:"asked"`
	Body   string `json:"body"`
	Status int    `json:"status"`
	work
}

func (a asked) String() string { return fmt.Sprintf("%d ms: %s", a.At, a.Asked) }

// telling is something the service was told, and what it did then.
type telling struct {
	At   int64  `json:"at"`
	Of   string `json:"of"` // positions, or a subscription to prices
	Rows string `json:"rows"`
	work
}

func (t telling) String() string { return fmt.Sprintf("%d ms: %s %s", t.At, t.Of, t.Rows) }

// step is something the service asks of the stream.
type step struct {
	At    int64           `json:"at"`
	What  string          `json:"what"`
	Given json.RawMessage `json:"given"`
	Gave  string          `json:"gave"`
	Over  int64           `json:"over"`
}

type ended struct {
	Connected bool  `json:"connected"`
	Active    int   `json:"active"`
	Wanted    int   `json:"wanted"`
	Heard     int64 `json:"heard"`
}

// life is a stream's: what Saxo and the service did, then what came of it.
type life struct {
	Kind        string `json:"kind"`
	Environment string `json:"environment"`
	Settings    struct {
		Refresh     int64 `json:"refresh"`
		Retry       int64 `json:"retry"`
		RetryAtMost int64 `json:"retry_at_most"`
		Authorise   int64 `json:"authorise"`
	} `json:"settings"`
	Tokens []struct {
		Token string `json:"token"`
		Since int64  `json:"since"`
	} `json:"tokens"`
	Connections []connection `json:"connections"`
	Steps       []step       `json:"steps"`

	Asked []asked   `json:"asked"`
	Told  []telling `json:"told"`
	Said  []event   `json:"said"`
	Ended ended     `json:"ended"`
}

func milliseconds(n int64) time.Duration { return time.Duration(n) * time.Millisecond }

func TestAStreamLivesAsPythonsDoes(t *testing.T) {
	reference.Each(t, "streams", func(python life) (err error) {
		synctest.Test(t, func(t *testing.T) { err = python.again(t) })
		return err
	})
}

// relived is a life lived again by Go's stream, with the same Saxo and the same service.
type relived struct {
	python life
	began  time.Time
	saxo   []*standIn    // its side of each connection
	alone  chan struct{} // holds one while the login is asked for its token

	mu    sync.Mutex
	token string // the REST client's
	named int
	life
}

func (python life) again(t *testing.T) error {
	r := &relived{python: python, began: time.Now(), alone: make(chan struct{}, 1), token: "first"}
	defer func() {
		for _, one := range r.saxo {
			_ = one.wire.Close()
		}
		time.Sleep(time.Minute) // whatever still waits on Saxo's side is done with
	}()
	options := Options{
		Client: r, Environment: saxo.Environment{Stream: "http://saxo/"}, Account: saxo.Account{Key: "AbC|dE==", ClientKey: "cL+k/=="}, Log: slog.New(lines{r}),
		RefreshEvery: milliseconds(python.Settings.Refresh), AuthoriseEvery: milliseconds(python.Settings.Authorise),
		RetryAfter: milliseconds(python.Settings.Retry), RetryAtMost: milliseconds(python.Settings.RetryAtMost),
	}
	if python.Environment == "simulation" {
		options.Environment.Stream += "sim/"
	}
	if python.Kind != "prices" {
		options.Positions = r.tellPositions
	}
	if python.Kind != "positions" {
		options.Prices = r.tellPrices
	}
	s := New(options)
	s.dial, s.name = r.dial, func(prefix string) string {
		r.named++
		return prefix + "-" + strconv.Itoa(r.named)
	}

	r.Steps = make([]step, len(python.Steps))
	service := sync.WaitGroup{}
	running := false
	for i, one := range python.Steps {
		if !running && (one.At > 0 || i > 0) {
			running = true
			service.Go(func() { s.Run(t.Context()) })
		}
		time.Sleep(time.Until(r.began.Add(milliseconds(one.At))))
		do := func() { r.Steps[i] = r.do(t, s, one) }
		if one.What == "follow" && running {
			service.Go(do)
		} else {
			do()
		}
	}
	service.Wait()
	r.Ended.Connected = s.Connected()
	r.Ended.Active, r.Ended.Wanted = s.Subscriptions()
	if heard := s.LastHeard(); !heard.IsZero() {
		r.Ended.Heard = heard.Sub(r.began).Milliseconds()
	}
	synctest.Wait()
	for _, one := range r.saxo {
		one.mu.Lock()
		r.Connections = append(r.Connections, one.connection)
		one.mu.Unlock()
	}
	return r.different()
}

// events says where two lists of what happened part.
func events[E fmt.Stringer](what string, got, want []E) error {
	for i := range max(len(got), len(want)) {
		one := func(of []E) string {
			if i < len(of) {
				return of[i].String()
			}
			return "nothing more"
		}
		if one(got) != one(want) {
			return reference.Different(fmt.Sprintf("%s, after %v", what, want[max(0, min(i, len(want))-5):min(i, len(want))]), one(got), one(want))
		}
	}
	return nil
}

// ofTheReader are the lines that only the reading of the stream writes, which are in order.
var ofTheReader = regexp.MustCompile(`^\w+ (Connecting|WebSocket connected|Position subscription created|Resetting|\d+ info-price|Heartbeat|Ignoring|` +
	`Error parsing|WebSocket closed: |Reconnecting|Stream error|Unexpected|Position \S+ removed|Text frame|Received|Failed to delete)`)

// different says what came of this life otherwise than of Python's. What two of the stream's tasks do at one moment comes in
// no order: it is compared by its text there.
func (r *relived) different() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inOrder := func(of life) life {
		slices.SortStableFunc(of.Asked, func(a, b asked) int { return cmp.Or(cmp.Compare(a.At, b.At), strings.Compare(a.Asked, b.Asked)) })
		slices.SortStableFunc(of.Told, func(a, b telling) int { return cmp.Or(cmp.Compare(a.At, b.At), strings.Compare(a.Of, b.Of)) })
		slices.SortStableFunc(of.Said, func(a, b event) int {
			first, second := ofTheReader.MatchString(a.what), ofTheReader.MatchString(b.what)
			switch {
			case a.at != b.at:
				return cmp.Compare(a.at, b.at)
			case first && second:
				return 0
			case first:
				return -1
			case second:
				return 1
			}
			return strings.Compare(a.what, b.what)
		})
		return of
	}
	got, want := inOrder(r.life), inOrder(r.python)
	wrong := []error{events("asked of Saxo", got.Asked, want.Asked), events("told", got.Told, want.Told), events("the log", got.Said, want.Said)}
	for i := range max(len(r.Connections), len(r.python.Connections)) {
		if i >= len(r.Connections) || i >= len(r.python.Connections) {
			wrong = append(wrong, reference.Different("connections", len(r.Connections), len(r.python.Connections)))
			break
		}
		got, want := r.Connections[i], r.python.Connections[i]
		if got.At != want.At || got.Address != want.Address {
			wrong = append(wrong, reference.Different(fmt.Sprintf("connection %d", i+1), []any{got.At, got.Address}, []any{want.At, want.Address}))
		}
		wrong = append(wrong, events(fmt.Sprintf("heard on connection %d", i+1), got.Heard, want.Heard))
	}
	for i, got := range r.Steps {
		if want := r.python.Steps[i]; got.Gave != want.Gave || got.Over != want.Over {
			wrong = append(wrong, reference.Different(fmt.Sprintf("%s at %d ms", want.What, want.At), []any{got.Gave, got.Over}, []any{want.Gave, want.Over}))
		}
	}
	if r.Ended != r.python.Ended {
		wrong = append(wrong, reference.Different("at the end", r.Ended, r.python.Ended))
	}
	if err := errors.Join(wrong...); err != nil {
		return fmt.Errorf("a stream of %s:\n%w", r.python.Kind, err)
	}
	return nil
}

func (r *relived) now() int64 { return time.Since(r.began).Round(time.Millisecond).Milliseconds() }

// do has the service ask something of the stream.
func (r *relived) do(t *testing.T, s *Stream, asked step) step {
	did := step{At: r.now(), What: asked.What}
	switch asked.What {
	case "follow":
		wanted := []struct {
			Reference   string   `json:"reference_id"`
			AssetType   string   `json:"asset_type"`
			UICs        []int    `json:"uics"`
			FieldGroups []string `json:"field_groups"`
		}{}
		if err := json.Unmarshal(asked.Given, &wanted); err != nil {
			t.Error(err)
		}
		subscriptions := make([]Subscription, len(wanted))
		for i, one := range wanted {
			subscriptions[i] = Subscription(one)
		}
		if err := s.Follow(t.Context(), subscriptions); err != nil {
			did.Gave = err.Error()
		}
	case "forget":
		positions := []string{}
		if err := json.Unmarshal(asked.Given, &positions); err != nil {
			t.Error(err)
		}
		did.Gave = strings.Join(s.Forget(positions...), " ")
	case "stop":
		s.Stop(t.Context())
	}
	did.Over = r.now()
	return did
}

// ── what the service is told ──

func (r *relived) tell(ctx context.Context, of string, rows []*pyjson.Object) error {
	r.mu.Lock()
	now := telling{At: r.now(), Of: of, Rows: string(pyjson.MustMarshal(rows, pyjson.Style{}))}
	r.Told = append(r.Told, now)
	for i := range r.python.Told {
		if then := &r.python.Told[i]; !then.used && then.Of == now.Of && then.Rows == now.Rows {
			then.used, now.work = true, then.work
			break
		}
	}
	r.mu.Unlock()
	return now.done(ctx)
}

func (r *relived) tellPositions(ctx context.Context, held []saxo.Position) error {
	rows := make([]*pyjson.Object, len(held))
	for i, position := range held {
		rows[i] = position.Raw
	}
	return r.tell(ctx, "positions", rows)
}

func (r *relived) tellPrices(ctx context.Context, prices Prices) error {
	uics := strings.ReplaceAll(fmt.Sprint(prices.Of.UICs), " ", ", ")
	of := fmt.Sprintf("%s %s %s %s %s", prices.Of.Reference, prices.Of.AssetType, uics, pytext.ReprOf(prices.Of.FieldGroups), prices.ContextID)
	return r.tell(ctx, of, prices.Rows)
}

// lines keeps what the stream logs.
type lines struct{ of *relived }

func (l lines) Enabled(context.Context, slog.Level) bool { return true }
func (l lines) WithGroup(string) slog.Handler            { return l }
func (l lines) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l lines) Handle(_ context.Context, line slog.Record) error {
	level := line.Level.String()
	switch line.Level {
	case slog.LevelWarn:
		level = "WARNING"
	case logging.LevelCritical:
		level = "CRITICAL"
	}
	// The question has Linux's number of this error; another machine has its own.
	message := strings.Replace(line.Message, fmt.Sprintf("[Errno %d]", int(syscall.ECONNREFUSED)), "[Errno 111]", 1)
	l.of.mu.Lock()
	defer l.of.mu.Unlock()
	l.of.Said = append(l.of.Said, event{l.of.now(), level + " " + message, ""})
	return nil
}

// ── Saxo's REST API ──

func (r *relived) Token(context.Context) (string, bool, error) {
	r.alone <- struct{}{}
	synctest.Wait() // it takes a moment, and the others go on meanwhile
	<-r.alone
	r.mu.Lock()
	defer r.mu.Unlock()
	given := ""
	for _, one := range r.python.Tokens {
		if one.Since <= r.now() {
			given = one.Token
		}
	}
	if why, failed := strings.CutPrefix(given, "!"); failed {
		return "", false, errors.New(why)
	}
	renewed := given != r.token
	r.token = given
	return given, renewed, nil
}

func (r *relived) answered(ctx context.Context, what string) (asked, error) {
	r.mu.Lock()
	now := asked{At: r.now(), Asked: what, work: work{Error: "Python did not ask this"}}
	r.Asked = append(r.Asked, now)
	for i := range r.python.Asked {
		if then := &r.python.Asked[i]; !then.used && then.Asked == what {
			then.used, now = true, *then
			break
		}
	}
	r.mu.Unlock()
	return now, now.done(ctx)
}

var feeds = map[saxo.Feed]string{saxo.PositionFeed: "positions", saxo.InfoPriceFeed: "prices"}

func (r *relived) Subscribe(ctx context.Context, feed saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error) {
	given, err := r.answered(ctx, "subscribe "+feeds[feed]+" "+string(pyjson.MustMarshal(asked, pyjson.Style{})))
	if err != nil {
		return nil, err
	}
	body, err := pyjson.UnmarshalString(given.Body)
	return body.(*pyjson.Object), err
}

func (r *relived) Unsubscribe(ctx context.Context, feed saxo.Feed, contextID, reference string) error {
	_, err := r.answered(ctx, strings.TrimSpace("unsubscribe "+feeds[feed]+" "+contextID+" "+reference))
	return err
}

func (r *relived) Authorise(ctx context.Context, contextID, token string) error {
	place := map[string]string{"live": "", "simulation": "/sim"}[r.python.Environment]
	given, err := r.answered(ctx, "authorise ws://saxo"+place+"/oapi/streaming/ws/authorize?contextid="+contextID+" Bearer "+token)
	if err == nil && given.Status != 202 {
		err = &saxo.Refusal{Status: given.Status, Body: given.Body}
	}
	return err
}

// ── Saxo's stream ──

func (r *relived) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	r.mu.Lock()
	python := connection{Opens: "refused"}
	if n := len(r.saxo); n < len(r.python.Connections) {
		python = r.python.Connections[n]
	}
	ours, theirs := net.Pipe()
	one := &standIn{wire: theirs, does: python, began: r.began, writing: make(chan struct{}, 1), connection: connection{At: r.now()}}
	r.saxo = append(r.saxo, one)
	r.mu.Unlock()
	if python.Opens == "refused" {
		if err := pause.For(ctx, milliseconds(python.After)); err != nil {
			return nil, err
		}
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}
	go one.serve()
	return ours, nil
}
