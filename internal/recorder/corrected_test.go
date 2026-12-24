package recorder

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// monthly are the tables of the month alone.
type monthly struct {
	tables
	made []pytime.Date
}

func (m *monthly) MakeRecorderMonths(_ context.Context, today pytime.Date) error {
	m.made = append(m.made, today)
	return nil
}

// refusing is a Saxo that takes no subscription, and what is done meanwhile.
type refusing struct{ meanwhile func() }

var errRefusedBySaxo = errors.New("Saxo says no")

func (r refusing) Follow(context.Context, []stream.Subscription) error {
	r.meanwhile()
	return errRefusedBySaxo
}
func (refusing) Subscriptions() (active, wanted int) { return 0, 1 }

func aRecorder(t *testing.T) *recorder {
	t.Helper()
	settings, err := history.RecorderFrom(configured(t, objectOf(t, `{"trade.config.price_recorder": {"enabled": true, "record_volume": true},
		"trade.config.general.timezone": "Europe/Paris",
		"trade.rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22}}]}`)))
	if err != nil {
		t.Fatal(err)
	}
	r := newRecorder(settings, nil, slog.New(slog.DiscardHandler))
	r.find = func(context.Context) ([]instrument, error) { return nil, nil }
	return r
}

// The bars of the first of a month have no table until then: what Saxo refuses must not put it off.
func TestTheMonthsTablesAreMadeWhateverSaxoRefuses(t *testing.T) {
	r, kept := aRecorder(t), &monthly{}
	r.tables, r.prices = kept, refusing{func() {}}
	if err := r.refresh(t.Context()); !errors.Is(err, errRefusedBySaxo) || len(kept.made) != 1 {
		t.Errorf("%v, and the months were made %d times", err, len(kept.made))
	}
	stopping, stop := context.WithCancel(t.Context())
	r.prices = refusing{stop}
	if err := r.refresh(stopping); err == nil || len(kept.made) != 1 {
		t.Errorf("as it stops: %v, and the months were made %d times", err, len(kept.made))
	}
}

func TestWhatIsSaidOfTheVolumeIsWhatIsDone(t *testing.T) {
	for _, c := range []struct {
		at        string
		midnight  bool // comes while Saxo is asked for the quotes alone
		said      string
		asksAgain bool
	}{
		{"2026-10-13T15:00:00Z", false, "no longer asked for until the recorder restarts (trade.config.price_recorder.record_volume).", false},
		{"2026-10-13T21:59:00Z", false, "asked for again tomorrow.", false},
		{"2026-10-13T21:59:59Z", true, "asked for again, a new day having begun.", true},
	} {
		synctest.Test(t, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339, c.at)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Until(at.Add(-volumeWithin)))
			r, said := aRecorder(t), ""
			r.tell = func(_ context.Context, text string) error { said = text; return nil }
			r.prices = refusing{func() {
				if c.midnight {
					time.Sleep(2 * time.Second)
					r.beginDay(pytime.Now())
				}
			}}
			r.watchVolume(t.Context())
			time.Sleep(volumeWithin)
			r.watchVolume(t.Context())
			if !strings.HasSuffix(said, "the volume is "+c.said) || r.counts != c.asksAgain {
				t.Errorf("at %s, it says %q, and it asks for the volume: %v", c.at, said, r.counts)
			}
		})
	}
}
