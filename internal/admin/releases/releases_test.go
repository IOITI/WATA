package releases

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

// friday is one, at 19:00 in New York: the market has closed.
var friday = time.Date(2026, 10, 30, 23, 0, 0, 0, time.UTC)

const hours = `{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 2, "trading_end_hour": 16, "timezone": "America/New_York"}}]}}`

// served is a server where the console runs, at a moment that a test moves, and what the console says.
type served struct {
	*Releases
	now       time.Time
	said      []string // on Telegram
	published []string // to the pages
	log       bytes.Buffer
}

func serve(t *testing.T) *served {
	t.Helper()
	folder := t.TempDir()
	s := &served{now: friday}
	s.Releases = &Releases{
		StatusFile: filepath.Join(folder, "status.json"), Folder: filepath.Join(folder, "deploy"), ConfigPath: filepath.Join(folder, "config.json"),
		Log: slog.New(slog.NewTextHandler(&s.log, nil)), Now: func() time.Time { return s.now },
		Notify:  func(_ context.Context, text string) error { s.said = append(s.said, text); return nil },
		Publish: func(kind string, data *pyjson.Object) { s.published = append(s.published, kind+" "+written(data)) },
	}
	return s
}

// says writes watadeploy's status, as another second begins: its file is another.
func (s *served) says(t *testing.T, status string) {
	t.Helper()
	if err := os.WriteFile(s.StatusFile, []byte(status), 0o600); err != nil {
		t.Fatal(err)
	}
	s.now = s.now.Add(time.Second)
	if err := os.Chtimes(s.StatusFile, s.now, s.now); err != nil {
		t.Fatal(err)
	}
}

// hears is what Telegram is told at the console's next look, and at the one after, where nothing is said twice.
func (s *served) hears(t *testing.T) []string {
	t.Helper()
	s.said = nil
	for range 2 {
		if err := s.look(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	return s.said
}

const waits = `"newest": "0.61.0", "containers": [
	{"container": "admin1", "role": "admin", "kind": "unchanged", "version": "0.61.0"}, {"container": "trader1", "role": "trader", "kind": "change", "version": "0.59.1"},
	{"container": "price_recorder1", "role": "price_recorder", "kind": "optional", "version": "0.59.1"}, {"container": "ta_engine1", "role": "ta_engine", "kind": "unchanged"}]`

func TestAnApplyThatWentSilentIsOverAndSaidSoOnce(t *testing.T) {
	s := serve(t)
	cut := `"id": "cut", "kind": "apply", "by": "watadeploy", "version": "0.61.0", "steps": []`
	// The longest silence of one that runs is some forty minutes: a dump, then every container stopped and started.
	s.says(t, `{`+waits+`, "at": "2026-10-30T22:15:00+00:00", "applying": {`+cut+`, "done": false}}`)
	if said := s.hears(t); len(said) > 0 || s.Applying(s.Status()) == nil || s.Summary().Get("applying") != true {
		t.Errorf("it still runs, and is said over: %q", said)
	}
	for _, ask := range []func() (*pyjson.Object, error){
		func() (*pyjson.Object, error) { return s.Ask([]string{"trader1"}, false, "x") },
		func() (*pyjson.Object, error) { return s.AskCleanup("x") },
	} {
		if _, err := ask(); !refuse.Is(err, refuse.NotPossible) || err.Error() != busy {
			t.Errorf("asked meanwhile: %v", err)
		}
	}
	s.says(t, `{`+waits+`, "at": "2026-10-30T21:55:00+00:00", "applying": {`+cut+`, "done": false}}`)
	if said := s.hears(t); s.Applying(s.Status()) != nil || s.Summary().Get("applying") != false || len(said) != 1 ||
		said[0] != "⚠️ WATA: what watadeploy was applying (0.61.0) stopped without a word: watastatus on the server says what runs" {
		t.Errorf("it is over, and this is said: %q", said)
	}
	if asked, err := s.Ask([]string{"trader1", "trader1"}, false, "x"); err != nil || !slices.Equal(asked.Get("containers").([]string), []string{"trader1"}) {
		t.Errorf("asked again: %v, %v", asked, err)
	}
	// watadeploy closes it under the same id at its next command: said already.
	s.says(t, `{`+waits+`, "applying": null, "last": {`+cut+`, "done": true, "error": "cut short", "finished_at": "2026-10-30T23:00:00+00:00"}}`)
	if said := s.hears(t); len(said) > 0 {
		t.Errorf("said a second time: %q", said)
	}
}

// A release that refuses the configuration is cured by the next one, or by a word corrected in the file when it is the newest.
func TestTheNewestReleaseIsNoCureForItself(t *testing.T) {
	for images, cure := range map[string]string{
		`{"image": "wata-base:0.59.1", "containers": ["trader1"], "accepted": false, "detail": "x"}`: "trader1 on wata-base:0.59.1 would not start on config.json as it is (x): apply 0.61.0 to it before it restarts",
		`{"image": "wata-base:0.61.0", "containers": ["admin1"], "accepted": false, "detail": "x"}`:  "admin1 on wata-base:0.61.0 would not start on config.json as it is (x): correct the file before it restarts",
		`{"image": "wata-base:0.61.0", "containers": [], "accepted": false, "detail": "x"}`:          "the newest release on wata-base:0.61.0 would not start on config.json as it is (x): correct the file before it is applied",
	} {
		s := serve(t)
		s.says(t, `{`+waits+`, "config": {"at": "2026-10-30T22:00:00+00:00", "images": [`+images+`]}}`)
		if said := s.hears(t); len(said) == 0 || said[0] != "⚠️ WATA: "+cure {
			t.Errorf("%q", said)
		}
	}
}

func TestWhatWaitsIsSaidOnceADayAfterTheClose(t *testing.T) {
	s := serve(t)
	if err := os.WriteFile(s.ConfigPath, []byte(hours), 0o600); err != nil {
		t.Fatal(err)
	}
	const reminder = "🕗 WATA 0.61.0 waits for price_recorder1, trader1: apply it from the System page, or with watadeploy apply on the server"
	for _, c := range []struct {
		at   time.Time
		want []string
	}{
		{friday.Add(-9 * time.Hour), nil}, // open
		{friday, []string{reminder}},
		{friday.Add(4*time.Hour + 59*time.Minute), nil},
		{friday.Add(24 * time.Hour), nil}, // a Saturday
		{friday.Add(3 * 24 * time.Hour), []string{reminder}},
	} {
		s.now = c.at
		s.says(t, `{`+waits+`}`)
		if said := s.hears(t); !slices.Equal(said, c.want) {
			t.Errorf("at %s this is said: %q", c.at, said)
		}
	}
	s.now = friday.Add(4 * 24 * time.Hour)
	s.says(t, `{"newest": "0.61.0", "containers": []}`)
	if said := s.hears(t); len(said) > 0 {
		t.Errorf("nothing waits, and this is said: %q", said)
	}
}

func TestThePagesAreToldWhenTheStatusChanges(t *testing.T) {
	s := serve(t)
	s.hears(t) // nothing yet
	s.says(t, `{`+waits+`}`)
	s.hears(t)
	s.says(t, `{`+waits+`, "applying": {"id": "a", "done": false}, "last": {"id": "b"}}`)
	s.hears(t)
	want := []string{`release {"applying": false, "last": null}`, `release {"applying": true, "last": "b"}`}
	if !slices.Equal(s.published, want) {
		t.Errorf("the pages are told %q, not %q", s.published, want)
	}
}

func TestAMessageTelegramDidNotTakeIsLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := serve(t)
		s.says(t, `{"newest": "0.61.0", "last": {"id": "a", "done": true, "finished_at": "2026-10-30T23:00:00+00:00"}, "cleanup": {"id": "c", "finished_at": "2026-10-30T23:00:00+00:00"}}`)
		s.Notify = func(ctx context.Context, _ string) error {
			if s.said = append(s.said, ""); len(s.said) > 1 {
				return errors.New("refused")
			}
			<-ctx.Done()
			return ctx.Err()
		}
		start := time.Now()
		if err := s.look(t.Context()); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took != tellWithin || len(s.said) != 2 {
			t.Errorf("%d messages were tried in %s", len(s.said), took)
		}
		const said = `msg="Could not say on Telegram what the deploy did, which is tried again: `
		for _, line := range []string{said + `"`, said + `refused"`} {
			if !strings.Contains(s.log.String(), line) {
				t.Errorf("the log lacks %s: %s", line, s.log.String())
			}
		}
		s.Notify = nil // no Telegram at all
		s.says(t, `{"newest": "0.61.0", "last": {"id": "b", "done": true}}`)
		if err := s.look(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

func TestTheConsoleLooksEveryFiveSecondsWhateverItFinds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := serve(t)
		s.says(t, `{`+waits+`, "last": {"id": "a", "done": true, "finished_at": "2026-10-30T23:00:00+00:00"}}`)
		if err := os.WriteFile(s.Folder, nil, 0o600); err != nil { // a file where the folder goes: nothing can be remembered
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() { s.Keep(ctx); close(ended) }()
		time.Sleep(11 * time.Second)
		stop()
		<-ended
		if got := strings.Count(s.log.String(), `msg="Could not read the release's status: mkdir `); got != 3 {
			t.Errorf("%d looks in eleven seconds: %s", got, s.log.String())
		}
		if len(s.said) != 1 || len(s.published) != 1 {
			t.Errorf("said %q, published %q", s.said, s.published)
		}
	})
}

func TestARequestThatCannotBeWrittenIsNotGivenAsAsked(t *testing.T) {
	s := serve(t)
	s.says(t, `{`+waits+`}`)
	if err := os.WriteFile(s.Folder, nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	if _, err := s.Ask([]string{"trader1"}, false, "x"); err == nil || refuse.Is(err, refuse.NotPossible) {
		t.Errorf("a request that is nowhere is said to be asked: %v", err)
	}
	// What was said and could not be written down is not said again at each look, but once it can be, it is.
	s.says(t, `{"newest": "0.61.0", "last": {"id": "a", "done": true, "finished_at": "2026-10-30T23:00:00+00:00"}}`)
	for range 3 {
		if err := s.look(t.Context()); err == nil || len(s.said) != 1 {
			t.Errorf("%v, and this is said: %q", err, s.said)
		}
	}
	if err := os.Remove(s.Folder); err != nil {
		t.Fatal(err)
	}
	if err := s.look(t.Context()); err != nil || len(s.said) != 1 {
		t.Errorf("%v, and this is said: %q", err, s.said)
	}
	if kept, err := os.ReadFile(filepath.Join(s.Folder, "announced.json")); err != nil || !strings.Contains(string(kept), `"applies": ["a"]`) {
		t.Errorf("remembered: %s, %v", kept, err)
	}
}

func TestWhatHoldsEachWaitingContainerBack(t *testing.T) {
	s := serve(t)
	s.says(t, `{`+waits+`}`)
	pages := &Pages{Releases: s.Releases, Situation: func(context.Context) (*deploy.Situation, error) {
		return &deploy.Situation{MarketOpen: true, PositionsOpen: new(int)}, nil
	}}
	held, _, err := pages.Held(t.Context(), s.Status())
	want := `{"trader1": "the market is open by WATA's hours", "price_recorder1": "the market is open by WATA's hours, and the bars it would miss are never fetched again"}`
	if err != nil || written(held) != want {
		t.Errorf("held back by %s, %v", written(held), err)
	}
	pages.Situation = func(context.Context) (*deploy.Situation, error) { return nil, errors.New("unread") }
	if _, _, err := pages.Held(t.Context(), s.Status()); err == nil {
		t.Error("guards that could not be read hold nothing back")
	}
}
