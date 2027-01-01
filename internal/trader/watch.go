package trader

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
)

const (
	unreachableFor = time.Minute      // a web server that cannot be polled for so long is said: no signal can come
	loginSaidEvery = 15 * time.Minute // a login Saxo does not renew
	loginLapsing   = 20 * time.Minute // how long before it lapses that is said with it
	// The session's level is read this often, more while WATA asks for the full one, which another app may take, and soon
	// after it asked: Saxo gives it shortly after.
	sessionEvery     = 5 * time.Minute
	fullSessionEvery = time.Minute
	sessionConfirmed = 10 * time.Second
	sessionSaidEvery = 15 * time.Minute // a refusal of it
)

// session is what is asked of Saxo about WATA's own (saxo.Client).
type session interface {
	Session(ctx context.Context) (saxo.Session, error)
	TakeFullTrading(ctx context.Context) error
}

// renewals say how the login goes (login.Login).
type renewals interface {
	Refused() string
	Lapses(ctx context.Context) (time.Time, error)
}

// watch is what the trader knows of its own state between two signals: whether it reaches the web server, how long no signal
// came, whether Saxo still renews the login, and at what level it serves the session. It says on Telegram what matters, and
// the heartbeat shows the rest to the console.
//
// Under the full level (FullTradingAndChat), Saxo serves an app delayed prices. One session of an account holds it, the last
// to ask: with full, the trader asks for it, and again when another took it. The services share one login, so one session.
type watch struct {
	log     *slog.Logger
	say     func(ctx context.Context, text string) error
	login   renewals
	session session
	zone    *time.Location
	silence pynum.Number // minutes without a signal, in trading hours, that are said; 0 for never
	hours   func(now time.Time) bool
	full    bool
	loss    func() *pyjson.Object // what the day may still lose, for the heartbeat; nil where orders are not sized to it

	mu sync.Mutex
	watched
}

// watched is what it saw. A moment that has not come is the zero one.
type watched struct {
	polledAt       time.Time
	unreachable    time.Time // since when
	pollError      string
	unreachableHas bool // been said
	signalAt       time.Time
	silenceHas     bool // been said

	refusedSince time.Time // since when Saxo does not renew the login
	refusal      string
	lapsesAt     time.Time
	loginSaidAt  time.Time

	seen          bool // the session's level was read
	level         saxo.Session
	levelAt       time.Time
	nextSession   time.Time
	askedAt       time.Time // for the full level
	askRefused    string
	askRefusedHas time.Time // been said, at
}

func newWatch(c *config.Config, zone *time.Location, hours func(time.Time) bool, log *slog.Logger) *watch {
	w := &watch{log: log, zone: zone, hours: hours, full: c.Value("trade.config.saxo_session.full_trading_level") == true}
	if minutes, is := pyjson.Kept(c.Value("reporting.signal_silence_minutes")); is && minutes.Float() > 0 {
		w.silence = minutes
	}
	// Counted from the start: a trader that starts is not yet one that heard nothing.
	w.signalAt = pytime.Now()
	return w
}

func (w *watch) clock(at time.Time) string { return at.In(w.zone).Format("15:04") }

// tell says something, without the lock: what it is about may change meanwhile.
func (w *watch) tell(ctx context.Context, text string) {
	if err := w.say(ctx, text); err != nil {
		w.log.Warn(fmt.Sprintf("Could not say %s: %s", pytext.Repr(text), broker.Repr(err)))
	}
}

// polled notes a poll of the web server, and what went wrong with it.
func (w *watch) polled(ctx context.Context, err error) {
	if said := w.notePoll(pytime.Now(), err); said != "" {
		w.tell(ctx, said)
	}
}

// notePoll gives what is to be said of a poll, "" for nothing.
func (w *watch) notePoll(now time.Time, err error) (said string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		w.polledAt = now
		if w.unreachableHas {
			said = "The trader reaches the web server again: signals arrive since " + w.clock(now) + "."
		}
		w.unreachable, w.pollError, w.unreachableHas = time.Time{}, "", false
		return said
	}
	if w.unreachable.IsZero() {
		w.unreachable = now
	}
	w.pollError = broker.Words(err)
	if !w.unreachableHas && now.Sub(w.unreachable) >= unreachableFor {
		w.unreachableHas = true
		return fmt.Sprintf("The trader cannot reach the web server since %s: no signal can arrive. Last: %s", w.clock(w.unreachable), w.pollError)
	}
	return ""
}

// heard notes a signal.
func (w *watch) heard() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.signalAt, w.silenceHas = pytime.Now(), false
}

// look looks at the rest. It is called between two signals.
func (w *watch) look(ctx context.Context) {
	w.lookForSignals(ctx)
	for _, one := range [...]func(ctx context.Context) error{w.lookAtLogin, w.lookAtSession} {
		if err := fault.Try(func() error { return one(ctx) }); err != nil && ctx.Err() == nil {
			w.log.Warn("Trader watch check failed: " + broker.Repr(err))
		}
	}
}

func (w *watch) lookForSignals(ctx context.Context) {
	if last, silent, due := w.silent(pytime.Now()); due {
		w.tell(ctx, fmt.Sprintf("No signal for %d min (the last at %s): TradingView's alerts, or the TA engine's signals, may have stopped.", int(silent.Minutes()), w.clock(last)))
	}
}

// silent says for how long no signal came, and whether that is to be said, once.
func (w *watch) silent(now time.Time) (last time.Time, silent time.Duration, due bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	last, silent = w.signalAt, now.Sub(w.signalAt)
	due = w.silence.Float() > 0 && !w.silenceHas && silent.Seconds() >= w.silence.Float()*60 && w.hours(now)
	w.silenceHas = w.silenceHas || due
	return last, silent, due
}

// lookAtLogin says that Saxo refuses to renew the login, and when it lapses: from then on, nothing can be sold.
func (w *watch) lookAtLogin(ctx context.Context) error {
	now := pytime.Now()
	lapses, err := w.login.Lapses(ctx)
	if err != nil {
		return err
	}
	if said := w.noteLogin(now, lapses, w.login.Refused()); said != "" {
		w.tell(ctx, said)
	}
	return nil
}

// noteLogin gives what is to be said of the login, "" for nothing.
func (w *watch) noteLogin(now, lapses time.Time, refusal string) (said string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lapsesAt = lapses
	if refusal == "" {
		if !w.refusedSince.IsZero() {
			said = "Saxo renews WATA's login again."
		}
		w.refusedSince, w.refusal, w.loginSaidAt = time.Time{}, "", time.Time{}
		return said
	}
	if w.refusedSince.IsZero() {
		w.refusedSince = now
	}
	w.refusal = refusal
	if !w.loginSaidAt.IsZero() && now.Sub(w.loginSaidAt) < loginSaidEvery {
		return ""
	}
	w.loginSaidAt = now
	said = fmt.Sprintf("Saxo refuses to renew WATA's login since %s: %s. No new position is taken meanwhile.", w.clock(w.refusedSince), refusal)
	if !lapses.IsZero() {
		said += " It lapses at " + w.clock(lapses)
		if left := lapses.Sub(now); left > 0 && left <= loginLapsing {
			said += fmt.Sprintf(", in %d min", int(left.Minutes()))
		}
		said += ": then nothing can be bought or sold until you sign in again (the System page, Saxo connection, or watasaxoauth on the server)."
	}
	return said
}

// lookAtSession reads the level Saxo serves the session at, says it when it is not the full one or changes, and asks for the
// full one when the operator wants it.
func (w *watch) lookAtSession(ctx context.Context) error {
	now := pytime.Now()
	w.mu.Lock()
	early := !w.nextSession.IsZero() && now.Before(w.nextSession)
	if !early {
		w.nextSession = now.Add(sessionEvery)
		if w.full {
			w.nextSession = now.Add(fullSessionEvery)
		}
	}
	w.mu.Unlock()
	if early {
		return nil
	}
	level, err := w.session.Session(ctx)
	if err != nil {
		return err
	}
	w.mu.Lock()
	before, known := w.level.TradeLevel, w.seen
	w.level, w.levelAt, w.seen = level, now, true
	w.mu.Unlock()
	isFull := level.TradeLevel == saxo.FullTrading
	switch {
	case w.full && !isFull:
		w.takeFullLevel(ctx, now, known && before == saxo.FullTrading)
	case known && before == level.TradeLevel:
	case isFull && w.full:
		w.tell(ctx, "Saxo serves WATA's session at its full level ("+saxo.FullTrading+"), as asked: real-time prices. "+
			"The account's other sessions (SaxoTraderGO) lose it while WATA holds it.")
	case isFull && known:
		w.tell(ctx, "Saxo serves WATA's session at its full level again ("+saxo.FullTrading+").")
	case isFull:
	default:
		w.tell(ctx, fmt.Sprintf("Saxo serves WATA's session at %s (data %s), not %s: Saxo gives a session below the full level delayed prices, "+
			"and an app logged in elsewhere (SaxoTraderGO) takes the full level. WATA buys no turbo on a quote Saxo says is delayed.",
			orNone(level.TradeLevel), orNone(level.DataLevel), saxo.FullTrading))
	}
	return nil
}

func (w *watch) takeFullLevel(ctx context.Context, now time.Time, taken bool) {
	w.mu.Lock()
	level := orNone(w.level.TradeLevel)
	w.mu.Unlock()
	if err := w.session.TakeFullTrading(ctx); err != nil {
		if ctx.Err() != nil {
			return // the trader stops
		}
		words := broker.Words(err)
		w.log.Warn("Saxo refused the full session level: " + words)
		w.mu.Lock()
		w.askRefused = words
		due := w.askRefusedHas.IsZero() || now.Sub(w.askRefusedHas) >= sessionSaidEvery
		if due {
			w.askRefusedHas = now
		}
		w.mu.Unlock()
		if due {
			w.tell(ctx, fmt.Sprintf("WATA asked Saxo for the full session level (%s) and Saxo refused: %s. The session stays at %s: delayed prices.",
				saxo.FullTrading, words, level))
		}
		return
	}
	w.mu.Lock()
	w.askedAt, w.askRefused, w.askRefusedHas = now, "", time.Time{}
	w.nextSession = now.Add(sessionConfirmed)
	w.mu.Unlock()
	w.log.Info("Asked Saxo for the full session level (the session was at " + level + ").")
	if taken {
		w.tell(ctx, fmt.Sprintf("Another session of the account took the full level (SaxoTraderGO?): WATA's session was at %s, "+
			"with delayed prices, at %s. WATA asked for it again.", level, w.clock(now)))
	}
}

// refusesEntries is why no entry is taken while Saxo does not renew the login, "" while it does.
func (w *watch) refusesEntries() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.refusedSince.IsZero() {
		return ""
	}
	return fmt.Sprintf("Breaking trading rule: Saxo refuses to renew WATA's login since %s: no new position until it is renewed (%s).",
		w.clock(w.refusedSince), w.refusal)
}

// figures are what the heartbeat shows of it.
func (w *watch) figures() *pyjson.Object {
	w.mu.Lock()
	defer w.mu.Unlock()
	silence, saw := any(nil), any(nil)
	if w.silence.Float() > 0 {
		if silence = w.silence; !w.silence.IsWhole() {
			silence = pynum.Real(math.Floor(w.silence.Float() * 60 / 60))
		}
	}
	if w.seen || w.full {
		level := &pyjson.Object{}
		if w.seen {
			level = pyjson.Obj("trade_level", nullable(w.level.TradeLevel), "data_level", nullable(w.level.DataLevel), "checked_at", moment(w.levelAt))
		}
		wanted := any(nil)
		if w.full {
			wanted = saxo.FullTrading
		}
		level.Set("wanted", wanted)
		level.Set("requested_at", moment(w.askedAt))
		level.Set("request_error", nullable(w.askRefused))
		saw = level
	}
	found := pyjson.Obj(
		"last_poll_at", moment(w.polledAt), "poll_failing_since", moment(w.unreachable), "poll_error", nullable(w.pollError),
		"last_signal_at", moment(w.signalAt), "signal_silence_minutes", silence, "signals_silent", w.silenceHas,
		"saxo_login", pyjson.Obj("renewal_failing_since", moment(w.refusedSince), "error", nullable(w.refusal), "lapses_at", moment(w.lapsesAt)),
		"saxo_session", saw,
	)
	if w.loss != nil {
		found.Set("day_limit", w.loss())
	}
	return found
}

func moment(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return pytime.ISO(at.UTC())
}

func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func orNone(text string) string {
	if text == "" {
		return "None"
	}
	return text
}
