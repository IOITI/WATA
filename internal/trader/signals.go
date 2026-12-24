package trader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
)

// keepsConnection is how long a connection to one of WATA's own servers is kept without a request, theirs and ours: longer
// than the trader's rehearsals are apart, so that a trade opens none.
const keepsConnection = 75 * time.Second

// source is where the signals come from (poller).
type source interface {
	// next gives those stored since the last call or, where no poll is held, all those there are.
	next(ctx context.Context) ([]*pyjson.Object, error)
	// held says whether next waits for a signal; otherwise it is called again after a pace.
	held() bool
	pace() time.Duration
}

// poller asks the web server for the signals it has stored. The server holds a poll until a signal comes, so that one is in
// hand as soon as it is stored.
type poller struct {
	client  *ask.Client
	address string
	token   string // "" when there is none: every poll is then refused, which the watch says
	log     *slog.Logger

	every  pynum.Number // milliseconds between two polls of a server that holds none
	holds  pynum.Number // milliseconds a poll may be held; 0 once the server is found to hold none
	newest int64        // the server's number of the last signal seen
}

const polling = "trade.config.signal_polling."

func newPoller(c *config.Config, token func() (string, error), log *slog.Logger) *poller {
	p := &poller{
		address: strings.TrimRight(c.Text(polling+"service_url", "http://web_server1:80"), "/"),
		every:   numberAt(c, polling+"interval_ms", 500), holds: numberAt(c, polling+"long_poll_wait_ms", 1000),
		log: logging.Named(log, "src.trade.signal_polling_client"),
	}
	var err error
	if p.token, err = token(); err != nil {
		p.log.Error(err.Error() + ": the web server will refuse every poll")
	}
	// A poll that is held stays open for that long, and that is no silence.
	p.client = ask.New(seconds(numberAt(c, polling+"request_timeout_seconds", 2).Float()+p.holds.Float()/1000), keepsConnection)
	return p
}

func (p *poller) held() bool          { return p.holds.Float() > 0 }
func (p *poller) pace() time.Duration { return seconds(p.every.Float() / 1000) }

func (p *poller) next(ctx context.Context) ([]*pyjson.Object, error) {
	request := ask.Request{Method: http.MethodGet, URL: p.address + "/latest-signals"}
	if p.token != "" {
		request.Headers = map[string]string{"Authorization": "Bearer " + p.token}
	}
	held := p.held()
	if held {
		request.Query = url.Values{"after": {strconv.FormatInt(p.newest, 10)}, "wait_ms": {p.holds.String()}}
	}
	asked := time.Now()
	answer, err := p.client.Do(ctx, request)
	if err != nil {
		return nil, err
	}
	if err := answer.Refused(); err != nil {
		return nil, err
	}
	signals, err := listed(answer)
	if err != nil || !held {
		return signals, err
	}
	// A web server of before the polls were held answers at once, with all it has and no number: asked again and again
	// without a pause, it would do nothing else.
	atOnce := len(signals) == 0 && time.Since(asked).Seconds() < p.holds.Float()/2000
	if atOnce || slices.ContainsFunc(signals, func(one *pyjson.Object) bool { return !one.Has("seq") }) {
		p.log.Warn(fmt.Sprintf("web_server does not support long-polling; falling back to polling every %sms.", p.every))
		p.holds = pynum.Whole(0)
		return signals, nil
	}
	for i, one := range signals {
		// Not the highest ever seen: the server counts from 0 again when it restarts.
		if number, _ := pyjson.Whole(one.Get("seq")); i == 0 || number > p.newest {
			p.newest = number
		}
	}
	return signals, nil
}

func listed(answer *ask.Answer) ([]*pyjson.Object, error) {
	value, err := answer.Read()
	if err != nil {
		return nil, err
	}
	list, is := value.([]any)
	signals := make([]*pyjson.Object, len(list))
	for i, one := range list {
		if signals[i], is = one.(*pyjson.Object); !is {
			break
		}
	}
	if !is {
		return nil, errors.New("the web server's answer is no list of signals")
	}
	return signals, nil
}

// inbox tells the signals the trader has not handled yet from those the web server goes on serving: it keeps the last one
// of each index until another replaces it.
type inbox struct {
	log     *slog.Logger
	journal *journal
	// A trader that starts handles no signal received earlier than that before: what is still served then is old, and a
	// close says nothing of its age.
	replays float64 // seconds
	// bought says why an entry stored before the start is not traded, "" when it is: the trader before may have bought for
	// it, and ended before it wrote that down. nil when nobody is asked.
	bought func(signal *pyjson.Object) string
	polled bool // once
	seen   recent
}

func newInbox(c *config.Config, journal *journal, log *slog.Logger) *inbox {
	return &inbox{log: log, journal: journal, replays: numberAt(c, polling+"startup_replay_max_age_seconds", 10).Float(), seen: recent{most: 256}}
}

// fresh gives those to handle, in their order. Each is given once.
func (in *inbox) fresh(signals []*pyjson.Object) []*pyjson.Object {
	var fresh []*pyjson.Object
	for _, one := range signals {
		id, _ := one.Get("signal_uuid").(string)
		if id != "" && !in.seen.first(id) {
			in.seen.again(id) // still served: it must not be forgotten before those that are not
			continue
		}
		if !in.polled && in.before(one) {
			in.log.Info(fmt.Sprintf("Not replaying signal stored before startup: action=%s indice=%s signal_uuid=%s",
				pytext.Str(one.Get("action")), pytext.Str(one.Get("indice")), pytext.Str(one.Get("signal_uuid"))))
			in.journal.record(one, ignored, "Stored before the trader started: not replayed", "", "")
			continue
		}
		if !in.polled && in.bought != nil {
			if why := in.bought(one); why != "" {
				in.log.Warn(fmt.Sprintf("Not trading signal %s: %s", id, why))
				in.journal.record(one, ignored, why, "", "")
				continue
			}
		}
		fresh = append(fresh, one)
	}
	in.polled = true
	return fresh
}

func (in *inbox) before(signal *pyjson.Object) bool {
	received, is := momentIn(signal, "received_timestamp")
	return !is || pytime.Now().Sub(received).Seconds() > in.replays
}

// momentIn reads a moment of a signal; false when it has none that can be read.
func momentIn(signal *pyjson.Object, key string) (at time.Time, is bool) {
	text, _ := signal.Get(key).(string)
	if text == "" {
		return at, false
	}
	at, aware, err := pytime.Parse(strings.ReplaceAll(text, "Z", "+00:00"))
	return at, err == nil && aware
}

// recent are the last ids seen, so many at most.
type recent struct {
	most int
	ids  []string // the oldest first
}

// first says whether an id is seen for the first time, and keeps it.
func (r *recent) first(id string) bool {
	if slices.Contains(r.ids, id) {
		return false
	}
	r.ids = append(r.ids, id)
	if len(r.ids) > r.most {
		r.ids = slices.Delete(r.ids, 0, 1)
	}
	return true
}

// again makes an id the last one seen.
func (r *recent) again(id string) {
	at := slices.Index(r.ids, id)
	r.ids = append(slices.Delete(r.ids, at, at+1), id)
}

func numberAt(c *config.Config, path string, otherwise int64) pynum.Number {
	if n, is := pyjson.Kept(c.Value(path)); is {
		return n
	}
	return pynum.Whole(otherwise)
}

func seconds(long float64) time.Duration { return time.Duration(long * float64(time.Second)) }

// boughtSince is how much earlier than a signal's reception, by Saxo's clock, a position may be said to have been opened that
// was bought for it.
const boughtSince = 2 * time.Second

// boughtBefore asks Saxo whether an entry stored before the trader started was traded already: a position opened since it was
// received, or an order to buy still at work. WATA's rows cannot say it: the trader before may have ended between Saxo's
// answer and them. While Saxo cannot, the entry is let go: bought twice, it would cost more than missed.
func (t *trader) boughtBefore(ctx context.Context, signal *pyjson.Object) string {
	const stored = "Stored before the trader started"
	if action := signal.Get("action"); action != "long" && action != "short" {
		return ""
	}
	received, _ := momentIn(signal, "received_timestamp") // it is known: the signal is recent enough
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	held, err := t.broker.Positions(ctx)
	if err == nil {
		for _, one := range held {
			if opened, _, err := pytime.Parse(one.OpenedAt); err != nil || !opened.Before(received.Add(-boughtSince)) {
				return fmt.Sprintf("%s, which bought position %s meanwhile: not traded twice", stored, one.ID)
			}
		}
		var orders []saxo.OpenOrder
		if orders, err = t.broker.OpenOrders(ctx); err == nil {
			for _, one := range orders {
				if one.Side == saxo.Buy {
					return fmt.Sprintf("%s, whose order %s to buy is still at work: not traded twice", stored, one.ID)
				}
			}
			return ""
		}
	}
	return fmt.Sprintf("%s, and Saxo could not say whether it was traded: %s", stored, broker.Words(err))
}
