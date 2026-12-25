package scheduler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/reference"
)

// configured is the tests' configuration with other values, each at its dotted path in a JSON object.
func configured(changes string) (*config.Config, error) {
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		return nil, err
	}
	data, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, err
	}
	values, err := pyjson.UnmarshalString(changes)
	if err != nil {
		return nil, err
	}
	for path, value := range values.(*pyjson.Object).All() {
		section, keys := data.(*pyjson.Object), strings.Split(path, ".")
		for _, key := range keys[:len(keys)-1] {
			section = section.Get(key).(*pyjson.Object)
		}
		section.Set(keys[len(keys)-1], value)
	}
	return config.New(data.(*pyjson.Object))
}

// event is something the service did: when, what (a line of its log, by its level, a message, by its queue, or a
// signal), and its words.
type event [3]string

// diary keeps what a service does, by the clock of the moment.
type diary struct{ events []event }

func (d *diary) add(what, words string) {
	d.events = append(d.events, event{pytime.ISO(pytime.Now()), what, words})
}

// said is what was done, without its moments.
func (d *diary) said() []string {
	said := []string{}
	for _, e := range d.events {
		said = append(said, e[1]+": "+e[2])
	}
	return said
}

func (d *diary) Enabled(context.Context, slog.Level) bool { return true }
func (d *diary) WithAttrs([]slog.Attr) slog.Handler       { return d }
func (d *diary) WithGroup(string) slog.Handler            { return d }
func (d *diary) Handle(_ context.Context, r slog.Record) error {
	d.add(r.Level.String(), r.Message)
	return nil
}

func seconds(s reference.Float) time.Duration {
	return time.Duration(float64(s) * float64(time.Second))
}

// nextBy is the next minute at which a zone's clocks read an hour, looked for one by one. Those of a night on which they
// change may read none that is asked for, or read it twice: the calendar says which it is.
func nextBy(at hour, now time.Time) time.Time {
	if at.Hour < 4 {
		for day := pytime.DateOf(now.In(at.zone)); ; day = day.Add(1) {
			if next := day.Localize(at.Hour, at.Minute, 0, at.zone); next.After(now) {
				return next.UTC()
			}
		}
	}
	for next := now.Truncate(time.Minute).Add(time.Minute); ; next = next.Add(time.Minute) {
		if by := next.In(at.zone); by.Hour() == at.Hour && by.Minute() == at.Minute {
			return next.UTC()
		}
	}
}

func TestAJobOfEveryDayIsDoneOnceADayAtItsHour(t *testing.T) {
	wrong := 0
	reference.Each(t, "turns", func(q struct {
		Zone, At     string
		Start, Until time.Time
		Late, Takes  reference.Float
		Asleep       []time.Time
		Due          []string
	}) error {
		zone, err := pytime.Zone(q.Zone)
		if err != nil {
			return err
		}
		at, err := hourOf(q.At, zone)
		if err != nil {
			return err
		}
		var got []string
		now := q.Start
		for next := at.daily(now, time.Time{}); !next.After(q.Until); next = at.daily(now, next) {
			if want := nextBy(at, now); !next.Equal(want) {
				return reference.Different(fmt.Sprintf("%s of %s, after %s", q.At, q.Zone, now), next, want)
			}
			if on := next.Add(seconds(q.Late)); on.After(now) {
				now = on
			}
			if q.Asleep != nil && !now.Before(q.Asleep[0]) && now.Before(q.Asleep[1]) {
				now = q.Asleep[1]
			}
			got = append(got, next.Format("2006-01-02T15:04"))
			now = now.Add(seconds(q.Takes))
		}
		if slices.Equal(got, q.Due) {
			return nil
		}
		// Python counted in UTC. Once the clocks change, it was an hour off or did it twice; and an hour that falls on
		// another day of UTC, it did every other day.
		clocks := func(t time.Time) int { _, east := t.In(zone).Zone(); return east }
		change := false
		for on := q.Start; on.Before(q.Until.Add(48 * time.Hour)); on = on.Add(24 * time.Hour) {
			change = change || clocks(on) != clocks(q.Start)
		}
		if !change && pytime.DateOf(nextBy(at, q.Start)) == pytime.DateOf(nextBy(at, q.Start).In(zone)) {
			return reference.Different(fmt.Sprintf("%s of %s, from %s", q.At, q.Zone, q.Start), got, q.Due)
		}
		wrong++
		return nil
	})
	if wrong < 20 && os.Getenv("WATA_REFERENCE") == "" {
		t.Errorf("Python was wrong %d times: the differences made on purpose are hardly asked", wrong)
	}
}

func TestTheServiceStartsAsPythonsDoes(t *testing.T) {
	reference.Each(t, "starts", func(q struct {
		Changes string
		Start   time.Time
		Lines   [][2]string
		Refused *string
		Due     []time.Time
	}) error {
		c, err := configured(q.Changes)
		if err != nil {
			return err
		}
		var did diary
		var due []string
		s, err := newService(c, slog.New(&did))
		if q.Refused != nil && (strings.HasPrefix(*q.Refused, "Invalid time format") || strings.HasPrefix(*q.Refused, "Rule with type 'day_trading' not found")) {
			if err != nil && err.Error() == "unknown timezone" && strings.Contains(q.Changes, `"trade.config.general.timezone": ""`) {
				return nil // for its other fault
			}
			return err // which the Go starts on
		}
		if err == nil {
			jobs := asPython(s)
			jobs.plan(q.Start)
			for i, j := range jobs {
				due = append(due, pytime.ISO(j.due))
				if at := (hour{market.Clock{Hour: 9}, s.trading}); i < 5 && i < len(q.Due) && !j.due.Equal(q.Due[i]) { // which Python has wrong
					if i == 0 {
						at.Hour = 22
					} else if i == 4 {
						at = s.close
					}
					q.Due[i] = nextBy(at, q.Start)
				}
			}
		}
		var lines, wantDue []string
		for _, line := range q.Lines {
			lines = append(lines, line[0]+": "+line[1])
		}
		for _, moment := range q.Due {
			wantDue = append(wantDue, pytime.ISO(moment.UTC()))
		}
		refused := "<nil>"
		if q.Refused != nil {
			refused = *q.Refused
		}
		if got, want := fmt.Sprintf("%q %q %v", did.said(), due, err), fmt.Sprintf("%q %q %s", lines, wantDue, refused); got != want {
			return reference.Different(q.Start.String()+" "+q.Changes, got, want)
		}
		return nil
	})
}

// asPython is a service's agenda without its last job, which Python has not: what RabbitMQ did not take is tried again.
func asPython(s *service) agenda {
	jobs := s.agenda()
	return jobs[:len(jobs)-1]
}

// next takes the first failure of a list, if there is one.
func next(failures *[]*string) error {
	if len(*failures) == 0 {
		return nil
	}
	first := (*failures)[0]
	*failures = (*failures)[1:]
	if first == nil {
		return nil
	}
	return errors.New(*first)
}

func TestTheServiceDoesWhatPythonsDoes(t *testing.T) {
	markettest.Pythons(t)
	reference.Each(t, "days", func(q struct {
		Changes          string
		Start, Until     time.Time
		Late, Takes      reference.Float
		NoToken          *string `json:"no_token"`
		Posts, Puts      []*string
		Sample, Settings *string
		Events           []event
	}) error {
		folder := t.TempDir()
		for name, text := range map[string]*string{"config.json": q.Settings, "latest.json": q.Sample} {
			if text != nil {
				if err := os.WriteFile(filepath.Join(folder, name), []byte(*text), 0o600); err != nil {
					return err
				}
			}
		}
		c, err := configured(q.Changes)
		if err != nil {
			return err
		}
		var did diary
		s, err := newService(c, slog.New(&did))
		if err != nil {
			return err
		}
		s.settings, s.sample = filepath.Join(folder, "config.json"), filepath.Join(folder, "latest.json")
		s.token = func() (string, error) {
			if q.NoToken != nil {
				return "", errors.New(*q.NoToken)
			}
			return "made-up", nil
		}
		s.post = func(_ context.Context, signal *pyjson.Object, token string) error {
			time.Sleep(seconds(q.Takes))
			did.add("signal", string(pyjson.MustMarshal(signal, pyjson.Style{})))
			if token != "made-up" {
				t.Errorf("a signal with the token %q", token)
			}
			return next(&q.Posts)
		}
		s.put = func(_ context.Context, queue rabbit.Queue, message []byte) error {
			if err := next(&q.Puts); err != nil {
				return err
			}
			did.add(queue.Name, string(message))
			return nil
		}
		did.events = nil // the lines of its start
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(time.Until(q.Start))
			jobs := asPython(s)
			jobs.plan(pytime.Now())
			for {
				first := slices.MinFunc(jobs, func(one, other *job) int { return one.due.Compare(other.due) }).due
				if first.After(q.Until) {
					return
				}
				time.Sleep(time.Until(first.Add(seconds(q.Late))))
				jobs.turn(t.Context(), slog.New(slog.DiscardHandler))
			}
		})
		for i := range max(len(did.events), len(q.Events)) {
			var got, want event
			if i < len(did.events) {
				got = did.events[i]
				got[2] = markettest.Said(got[2])
			}
			if i < len(q.Events) {
				want = q.Events[i]
			}
			if got != want {
				return reference.Different(fmt.Sprintf("from %s, thing %d", q.Start, i), fmt.Sprintf("%q", got), fmt.Sprintf("%q", want))
			}
		}
		return nil
	})
}

// closing is a signal as the service sends it.
var closing = pyjson.Obj("action", "close-position", "indice", "n/a")

// play answers one request as a faulty server does, once it has read it whole.
func play(t *testing.T, sent, then string, over <-chan struct{}) (port string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer func() { _ = listener.Close() }()
		line, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = line.Close() }()
		asked, body := make([]byte, 0, 4096), []byte(nil)
		for !strings.HasSuffix(string(body), "}") {
			part := make([]byte, 4096)
			n, err := line.Read(part)
			if err != nil {
				return
			}
			asked = append(asked, part[:n]...)
			_, after, _ := strings.Cut(string(asked), "\r\n\r\n")
			body = []byte(after)
		}
		_, _ = io.WriteString(line, sent)
		switch then {
		case "silence":
			<-over
		case "reset":
			_ = line.(*net.TCPConn).SetLinger(0)
		}
	}()
	_, port, _ = net.SplitHostPort(listener.Addr().String())
	return port
}

func TestWhyTheWebServerDidNotTakeASignalIsSaidAsPythonSaysIt(t *testing.T) {
	code := regexp.MustCompile(`^\[Errno \d+\]`) // the system's own
	reference.Each(t, "refusals", func(q struct{ Name, Sent, Then, Words string }) error {
		over := make(chan struct{})
		defer close(over)
		port := "1"
		if q.Name != "nobody listens" {
			port = play(t, q.Sent, q.Then, over)
		}
		c, err := configured(`{"trade.config.signal_polling": {"service_url": "http://127.0.0.1:` + port + `/", "request_timeout_seconds": 0.2}}`)
		if err != nil {
			return err
		}
		got := ""
		if err := toWebServer(c)(t.Context(), closing, "made-up"); err != nil {
			got = code.ReplaceAllString(strings.ReplaceAll(words(err), "127.0.0.1:"+port, "127.0.0.1:PORT"), "[Errno N]")
		}
		q.Words, _, _ = strings.Cut(q.Words, ": bytearray") // the line that is none is not quoted
		if got != q.Words {
			return reference.Different(q.Name, got, q.Words)
		}
		return nil
	})
}

func TestWhatIsAskedOfTheWebServer(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, fmt.Sprintf("%s %s %s %s %s", r.Method, r.URL, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), body))
	}))
	defer server.Close()
	for _, address := range []string{server.URL, server.URL + "//"} {
		c, err := configured(`{"trade.config.signal_polling": {"service_url": "` + address + `"}}`)
		if err != nil {
			t.Fatal(err)
		}
		if err := toWebServer(c)(t.Context(), closing, "made-up"); err != nil {
			t.Error(err)
		}
	}
	want := `POST /internal/signal Bearer made-up application/json {"action": "close-position", "indice": "n/a"}`
	if !slices.Equal(asked, []string{want, want}) {
		t.Errorf("asked %q", asked)
	}
}

// aService is one whose web server and queues do as they are told, and what it did.
func aService(t *testing.T, post func(ctx context.Context) error) (*service, *diary) {
	t.Helper()
	c, err := configured(`{"trade.rules": [
		{"rule_type": "allowed_indices", "rule_name": "a", "rule_config": {"indice_ids": {}}},
		{"rule_type": "market_closed_dates", "rule_name": "b", "rule_config": {"market_closed_dates": []}},
		{"rule_type": "signal_validation", "rule_name": "c", "rule_config": {"max_signal_age_seconds": 8}},
		{"rule_type": "market_hours", "rule_name": "d", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22, "risky_trading_start_hour": 21, "risky_trading_start_minute": 54}},
		{"rule_type": "day_trading", "rule_name": "e", "rule_config": {"percent_profit_wanted_per_days": 1.7, "max_day_loss_percent": -25.0,
			"dont_enter_trade_if_day_profit_is_more_than": 1.25, "close_position_time": "21:55"}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	did := &diary{}
	s, err := newService(c, slog.New(did))
	if err != nil {
		t.Fatal(err)
	}
	did.events = nil
	s.token = func() (string, error) { return "made-up", nil }
	s.post = func(ctx context.Context, _ *pyjson.Object, _ string) error {
		did.add("signal", "")
		return post(ctx)
	}
	s.put = func(ctx context.Context, queue rabbit.Queue, _ []byte) error {
		did.add(queue.Name, "")
		return ctx.Err()
	}
	return s, did
}

// told is what a service did, each thing after how long since a moment, and its lines no longer than they need be.
func told(did *diary, since time.Time) []string {
	var told []string
	for _, e := range did.events {
		at, _, _ := pytime.Parse(e[0])
		words, _, _ := strings.Cut(e[2], ", message ")
		told = append(told, strings.TrimSpace(fmt.Sprintf("%s %s %s", at.Sub(since), e[1], words)))
	}
	return told
}

func TestASignalIsTriedThreeTimesAndThenSaid(t *testing.T) {
	const failed = "The scheduler could not send"
	for name, c := range map[string]struct {
		failures int
		want     []string
	}{
		"taken at once":     {0, []string{"0s signal", "0s INFO Sent internal signal to web_server: {'action': 'close-position', 'indice': 'n/a'}"}},
		"taken in the end":  {2, []string{"0s signal", "2s signal", "6s signal", "6s INFO Sent internal signal to web_server: {'action': 'close-position', 'indice': 'n/a'}"}},
		"not taken, so say": {3, []string{"0s signal", "2s signal", "6s signal", "6s ERROR Failed to send internal signal to web_server: failure 3", "6s telegram_channel", "6s INFO Send message to channel telegram_channel"}},
	} {
		synctest.Test(t, func(t *testing.T) {
			tries := 0
			s, did := aService(t, func(context.Context) error {
				if tries++; tries <= c.failures {
					return fmt.Errorf("failure %d", tries) // the last one is said
				}
				return nil
			})
			began := pytime.Now()
			s.signal(t.Context(), closing)
			if got := told(did, began); !slices.Equal(got, c.want) {
				t.Errorf("%s: %q", name, got)
			}
			if c.failures > 2 && !strings.Contains(did.events[len(did.events)-1][2], failed+" close-position to the web server: failure 3. ") {
				t.Errorf("%s: said on Telegram %s", name, did.events[len(did.events)-1][2])
			}
		})
	}
}

func TestWhatIsInHandIsFinishedWhenDockerStopsTheService(t *testing.T) {
	hung := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	refused := func(context.Context) error { return errors.New("refused") }
	for name, c := range map[string]struct {
		post func(ctx context.Context) error
		want []string
	}{
		"a web server that starts again": {refused, []string{
			"0s signal", "2s signal", "6s signal", "6s ERROR Failed to send internal signal to web_server: refused", "6s telegram_channel", "6s INFO Send message to channel telegram_channel",
		}},
		"a web server that says nothing": {hung, []string{
			"0s signal", "8s ERROR Failed to send internal signal to web_server: timed out", "8s telegram_channel", "8s INFO Send message to channel telegram_channel",
		}},
	} {
		synctest.Test(t, func(t *testing.T) {
			s, did := aService(t, c.post)
			ctx, stop := context.WithCancel(t.Context())
			time.AfterFunc(time.Second, stop)
			began := pytime.Now()
			s.signal(ctx, closing)
			if got := told(did, began); !slices.Equal(got, c.want) {
				t.Errorf("%s: %q", name, got)
			}
		})
	}
}

func TestTheJobsAreDoneAtTheirHourAndNoneOnceStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, did := aService(t, func(context.Context) error { return nil })
		start := time.Date(2026, 11, 24, 20, 54, 30, 250_000_000, time.UTC)
		time.Sleep(time.Until(start))
		ctx, stop := context.WithCancel(t.Context())
		time.AfterFunc(65*time.Minute+45*time.Second, stop)
		// The hour of the close, 21:55 in Paris, passes while the credentials are waited for.
		s.run(ctx, func() { time.Sleep(credentialsWithin) })
		want := []string{
			"2m0s INFO WATA scheduler is running", "2m0s signal", "2m0s INFO Sent internal signal to web_server: {'action': 'close-position', 'indice': 'n/a', " +
				"'signal_timestamp': '2026-11-24T20:56:30Z', 'alert_timestamp': '2026-11-24T20:56:30Z'}",
			"5m30s trading-ops", "5m30s INFO Send message to channel trading-ops", "1h5m45s INFO WATA scheduler stopped",
		}
		if got := told(did, start); !slices.Equal(got, want) {
			t.Errorf("%q", got)
		}
	})
}

func TestAServiceStoppedAsItWaitsForItsCredentialsSaysThatItRanAndStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, did := aService(t, nil)
		over, stop := context.WithCancel(t.Context())
		s.run(over, stop)
		if got, want := did.said(), []string{"INFO: WATA scheduler is running", "INFO: WATA scheduler stopped"}; !slices.Equal(got, want) {
			t.Errorf("%q", got)
		}
	})
}

func TestAMessageRabbitMQDoesNotTakeIsSaid(t *testing.T) {
	s, did := aService(t, nil)
	c, err := configured(`{"rabbitmq.hostname": "127.0.0.1:1"}`)
	if err != nil {
		t.Fatal(err)
	}
	s.put = toQueue(rabbit.FromConfig(c, slog.New(slog.DiscardHandler)))
	s.askReport(t.Context())
	if said := did.said(); len(said) != 1 || !strings.HasPrefix(said[0], "ERROR: Failed to connect to RabbitMQ: ") || strings.Contains(said[0], "password") {
		t.Errorf("%q", said)
	}
}

func TestAMessageIsLeftInItsQueue(t *testing.T) {
	address := os.Getenv("WATA_TEST_RABBITMQ")
	if address == "" {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatal("WATA_TEST_RABBITMQ names no RabbitMQ, and this run is meant to use one")
		}
		t.Skip("WATA_TEST_RABBITMQ names no RabbitMQ (python -m conformance.fakes.broker stands in for one)")
	}
	login, host, _ := strings.Cut(address, "@")
	user, password, _ := strings.Cut(login, ":")
	c, err := configured(`{"rabbitmq.hostname": ` + strconv.Quote(host) + `, "rabbitmq.authentication": {"username": ` + strconv.Quote(user) + `, "password": ` + strconv.Quote(password) + `}}`)
	if err != nil {
		t.Fatal(err)
	}
	server := rabbit.FromConfig(c, slog.New(slog.DiscardHandler))
	const mine = `{"action": "daily_stats", "indice": "a test of the scheduler"}`
	if err := toQueue(server)(t.Context(), rabbit.Ops, []byte(mine)); err != nil {
		t.Fatal(err)
	}
	ctx, done := context.WithTimeout(t.Context(), 10*time.Second)
	defer done()
	server.Consume(ctx, rabbit.Ops, func(message []byte) error {
		if string(message) == mine { // and not one that another test left there
			done()
		}
		return nil
	})
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Error("the message never came")
	}
}
