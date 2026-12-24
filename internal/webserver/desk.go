package webserver

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/schema"
	"github.com/IOITI/wata/internal/vault"
	"github.com/IOITI/wata/internal/web"
)

const (
	// keyHeader brings the key of a signal of the TA engine's, which it sends again under the same one when it got no answer.
	keyHeader = "X-WATA-Signal-Key"
	// dated is how a signal says its moments.
	dated = "%Y-%m-%dT%H:%M:%SZ"
	// mostAhead is how far ahead of this server's clock a signal may be dated. The newest of an index is kept: one of the
	// year 9999 would pass over every later one, closes included. TradingView dates an alert by its bar's opening, the TA
	// engine by its bar's close, the scheduler and the console by now.
	mostAhead = 5 * time.Minute
	// longestWait is how long a poll is held at most.
	longestWait = 30_000 // ms
)

// desk is where the signals are brought, and where the trader asks for them.
type desk struct {
	doors

	form    *schema.Schema
	sources rules.Sources
	stated  *pyjson.Object // the same, in the configuration's order
	store   *store
	taken   *keys
	ignored *passedOver
	log     *slog.Logger
	kept    *slog.Logger // what the store does with a signal is said under a name of its own
	out     io.Writer    // where each request from outside is named, by many at once: stdout, for Docker
}

func newDesk(c *config.Config, open doors, log *slog.Logger, out io.Writer) *desk {
	sources, stated := rules.SourcesFrom(c.Value(rules.SignalSourcesPath)), &pyjson.Object{}
	for index := range c.Section(rules.SignalSourcesPath).Keys() {
		if source, set := sources[index]; set {
			stated.Set(index, string(source))
		}
	}
	return &desk{
		doors: open, form: schema.Webhook(), sources: sources, stated: stated,
		store: newStore(pytime.Now().UnixMilli()), taken: &keys{most: keysKept}, ignored: &passedOver{},
		log: log, kept: logging.Named(log, "src.web_server.signal_store"), out: out,
	}
}

// handler answers each request. What it could not answer is said in faults, and to its sender as an error of the server's:
// a body that is no JSON among them.
func (d *desk) handler(faults *slog.Logger) http.Handler {
	server := web.NewServer(faults, nil)
	server.Post("/webhook", d.alert)
	services := server.Behind(d.fromInside)
	services.Post(signalPath, d.signal)
	services.Post(warmPath, d.rehearsal)
	services.Get(alertsPath, d.state)
	services.Get(pollPath, d.poll)
	return d.fromKnown(server)
}

type alerted struct {
	Token *string `query:"token"`
}

// alert takes one of TradingView's alerts.
func (d *desk) alert(r *http.Request, in *alerted) (any, error) {
	received := pytime.Now()
	if in.Token == nil || *in.Token == "" {
		d.log.Warn("No token provided in the query parameters.")
		return refused(http.StatusBadRequest, "Missing token parameter")
	}
	if !d.opens(vault.WebhookToken, *in.Token) {
		d.log.Warn("Token verification failed: Unauthorized")
		return refused(http.StatusUnauthorized, "Unauthorized")
	}
	data, wrong, err := d.read(r)
	if err != nil {
		return nil, err
	}
	if wrong != nil {
		d.log.Warn(fmt.Sprintf("Invalid data received from from %s: %s", hostOf(r), wrong))
		return refused(http.StatusBadRequest, "Bad Request")
	}
	one, undated := signalOf(data, received)
	if undated == nil && d.ahead(one, data, received) {
		return refused(http.StatusBadRequest, tooFarAhead)
	}
	if d.sources.Of(one.index) == rules.Engine {
		// Answered, so that TradingView does not say that it failed.
		d.ignored.note(one.index, one.received, one.action)
		d.log.Info(fmt.Sprintf("Webhook signal for indice=%s ignored: that index takes the TA engine's signals (%s): %s",
			one.index, rules.SignalSourcesPath, pytext.ReprOf(data)))
		return pyjson.Obj("status", "ignored", "reason", one.index+" takes the TA engine's signals"), nil
	}
	if undated != nil {
		return d.undated(data)
	}
	answer := d.keep(one)
	d.log.Info(fmt.Sprintf("Received data from %s : %s", hostOf(r), pytext.ReprOf(data)))
	return answer, nil
}

// signal takes one of the other services': the TA engine's, the scheduler's close of the day, the console's.
func (d *desk) signal(r *http.Request, _ *struct{}) (any, error) {
	received := pytime.Now()
	data, wrong, err := d.read(r)
	if err != nil {
		return nil, err
	}
	if wrong != nil {
		d.log.Warn("Invalid internal signal payload: " + wrong.Error())
		return refused(http.StatusBadRequest, "Bad Request")
	}
	one, undated := signalOf(data, received)
	if undated != nil {
		return d.undated(data)
	}
	if d.ahead(one, data, received) {
		return refused(http.StatusBadRequest, tooFarAhead)
	}
	if key, is := keyOf(r); is {
		if first := d.taken.claim(key, one.uuid); first != one.uuid {
			d.log.Info(fmt.Sprintf("Internal signal sent again under its key: taken once, as %s: %s", first, pytext.ReprOf(data)))
			return pyjson.Obj("status", "success", "signal_uuid", first, "repeated", true), nil
		}
	}
	answer := d.keep(one)
	d.log.Info("Received internal signal: " + pytext.ReprOf(data))
	return answer, nil
}

// rehearsal goes a signal's way and leaves nothing on it: what a signal runs through has gone cold after a quiet hour. The
// TA engine sends a made-up signal every 20 s while a rule is live. It is read and checked as one, and wakes the trader's
// poll, which finds nothing new and waits on.
func (d *desk) rehearsal(r *http.Request, _ *struct{}) (any, error) {
	received := pytime.Now()
	data, wrong, err := d.read(r)
	if err != nil {
		return nil, err
	}
	if wrong != nil {
		return refused(http.StatusBadRequest, "Bad Request")
	}
	_, _ = keyOf(r)
	one, undated := signalOf(data, received)
	if undated != nil {
		return d.undated(data)
	}
	d.store.rehearse(one)
	return pyjson.Obj("status", "warm"), nil
}

// state says which source each index takes its signals from, and the alerts passed over since the start.
func (d *desk) state(*http.Request, *struct{}) (any, error) {
	return pyjson.Obj("sources", d.stated, "ignored", d.ignored.object()), nil
}

type polled struct {
	After *int64 `query:"after"`
	Wait  int64  `query:"wait_ms" default:"0"`
}

// poll gives the trader what is new since the last signal it saw, and waits for it; without a place to begin at, the newest
// signal of each index.
func (d *desk) poll(r *http.Request, in *polled) (any, error) {
	if in.After == nil {
		return written(d.store.all()), nil
	}
	wait := time.Duration(min(max(in.Wait, 0), longestWait)) * time.Millisecond
	found, err := d.store.newer(r.Context(), *in.After, wait)
	if err != nil {
		return nil, err
	}
	return written(found), nil
}

func written(signals []*signal) []*pyjson.Object {
	all := make([]*pyjson.Object, len(signals))
	for i, one := range signals {
		all[i] = one.object()
	}
	return all
}

// read is the signal that a request brings, or what is wrong with it.
func (d *desk) read(r *http.Request) (data *pyjson.Object, wrong, err error) {
	content, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, nil, err
	}
	brought, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, nil, err
	}
	if err := d.form.Check(brought); err != nil {
		wrong, is := errors.AsType[*schema.Error](err)
		if !is {
			return nil, nil, err
		}
		return nil, wrong, nil
	}
	data = brought.(*pyjson.Object)
	// The form lets through a confidence of NaN, and half of a pair of UTF-16's. No answer can say them: each poll would fail
	// for as long as such a signal is kept.
	if _, err := web.JSON(http.StatusOK, data, nil); err != nil {
		return nil, fmt.Errorf("what no answer could say: %w", err), nil
	}
	return data, nil, nil
}

// signalOf is a signal to keep, made of what was brought. It is given whole beside an error too, which is a moment that no
// calendar has.
func signalOf(data *pyjson.Object, received time.Time) (*signal, error) {
	text := func(name string) string { return data.Get(name).(string) }
	one := &signal{
		action: text("action"), index: text("indice"), uuid: uuid.New().String(), dated: text("signal_timestamp"), alerted: text("alert_timestamp"),
		received: received.Format("2006-01-02T15:04:05.000") + "Z", confidence: data.Get("confidence"),
	}
	var err error
	one.at, err = pytime.Strptime(one.dated, dated)
	return one, err
}

// undated refuses a signal whose moment has the form of one and is on no calendar, a 30 February.
func (d *desk) undated(data *pyjson.Object) (any, error) {
	const why = "signal_timestamp is on no calendar"
	d.log.Warn(fmt.Sprintf("Signal refused: its %s: %s", why, pytext.ReprOf(data)))
	return refused(http.StatusBadRequest, why)
}

const tooFarAhead = "signal_timestamp is ahead of the server's clock"

func (d *desk) ahead(one *signal, data *pyjson.Object, received time.Time) bool {
	if one.at.Sub(received) <= mostAhead {
		return false
	}
	d.log.Warn(fmt.Sprintf("Signal refused: its %s: %s", tooFarAhead, pytext.ReprOf(data)))
	return true
}

// keep stores a signal, and answers its sender: one passed over for a newer signal is never said a success.
func (d *desk) keep(one *signal) *pyjson.Object {
	if why := d.store.put(one); why != "" {
		d.kept.Info(why)
		return pyjson.Obj("status", "superseded", "signal_uuid", one.uuid, "reason", fmt.Sprintf("a newer signal of %s is kept", one.index))
	}
	d.log.Info(fmt.Sprintf("Stored signal for indice=%s: %s", one.index, pytext.ReprOf(one.object())))
	return pyjson.Obj("status", "success", "signal_uuid", one.uuid)
}

// keyOf is the key a signal comes under, when it is one.
func keyOf(r *http.Request) (key string, is bool) {
	key, _ = web.Header(r, keyHeader)
	return key, key != "" && pytext.Len(key) <= longestKey
}

func refused(status int, why string) (any, error) {
	return web.JSON(status, pyjson.Obj("error", why), nil)
}
