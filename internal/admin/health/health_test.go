package health

import (
	"fmt"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// answer is what Python said of a thing.
type answer struct {
	Status Status
	Detail string
}

func (a answer) of(asked any, status Status, detail string) error {
	if status != a.Status || detail != a.Detail {
		return reference.Different(fmt.Sprint(asked), fmt.Sprint(status, ": ", detail), fmt.Sprint(a.Status, ": ", a.Detail))
	}
	return nil
}

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := value.(*pyjson.Object)
	return read
}

func moment(t *testing.T, text string) time.Time {
	t.Helper()
	at, _, err := pytime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestTheWebServerIsAskedWhereItsSignalsComeFrom(t *testing.T) {
	reference.Each(t, "web_server", func(c struct {
		answer
		Signals int
		Webhook string
		Live    []string
	}) error {
		entry := webServerEntry(c.Signals, object(t, c.Webhook), c.Live)
		return c.of(c.Webhook, entry.Status, entry.Detail)
	})
}

func TestTheWatchlistSaysWhatItHolds(t *testing.T) {
	reference.Each(t, "watchlist", func(c struct {
		answer
		Snapshot string
	}) error {
		entry := watchlistEntry(object(t, c.Snapshot))
		return c.of(c.Snapshot, entry.Status, entry.Detail)
	})
}

func TestTheRecorderIsJudgedByItsLastTenSeconds(t *testing.T) {
	reference.Each(t, "recorder", func(c struct {
		answer
		At      *string
		Bars    int
		Trading bool
		Now     string
	}) error {
		var at time.Time
		if c.At != nil {
			at = moment(t, *c.At)
		}
		status, detail := RecorderState(at, c.Bars, c.Trading, moment(t, c.Now))
		return c.of(at, status, detail)
	})
}

// written is the row a service writes of itself, nil when it never did.
type written struct {
	Last *struct {
		At      string `json:"updated_at"`
		State   *string
		Detail  *string
		Figures string
	}
	Now string
}

func (w written) sign(t *testing.T) (last *Sign, now time.Time) {
	t.Helper()
	if w.Last != nil {
		last = &Sign{At: moment(t, w.Last.At), Figures: object(t, w.Last.Figures)}
		if w.Last.State != nil {
			last.State = *w.Last.State
		}
		if w.Last.Detail != nil {
			last.Detail = *w.Last.Detail
		}
	}
	return last, moment(t, w.Now)
}

func TestTheFeedSaysWhereItIs(t *testing.T) {
	reference.Each(t, "feed", func(c struct {
		answer
		written
		On bool
	}) error {
		last, now := c.sign(t)
		status, detail := FeedState(c.On, last, now)
		return c.of(fmt.Sprint(c.On, " ", last), status, detail)
	})
}

func TestTheEngineSaysWhereItIs(t *testing.T) {
	reference.Each(t, "engine", func(c struct {
		answer
		written
		On bool
	}) error {
		last, now := c.sign(t)
		status, detail := EngineState(c.On, last, now)
		return c.of(fmt.Sprint(c.On, " ", last), status, detail)
	})
}

func TestTheCalendarsSayWhenTheyEnd(t *testing.T) {
	markettest.Pythons(t)
	reference.Each(t, "calendars", func(c struct {
		Read  bool
		Kinds []string
		Today string
		Said  []answer
	}) error {
		news, days := market.News(), market.Days()
		if !c.Read {
			news, days = nil, nil
		}
		today, err := pytime.ParseDate(c.Today)
		if err != nil {
			return err
		}
		for i, entry := range []Entry{newsEntry(news, today, c.Kinds), daysEntry(days, today)} {
			if err := c.Said[i].of(c.Today, entry.Status, markettest.Said(entry.Detail)); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestTheLastNightsDumpIsSaid(t *testing.T) {
	reference.Each(t, "backups", func(c struct {
		answer
		Last, Now, Zone string
	}) error {
		entry := backupsEntry(object(t, c.Last), moment(t, c.Now), pytime.MustZone(c.Zone))
		return c.of(c.Last, entry.Status, entry.Detail)
	})
}

// beaten is what a service said of itself at a moment.
type beaten struct {
	answer
	At, Figures, Now, Zone string
}

func (b beaten) judged(t *testing.T, id string) error {
	t.Helper()
	beats := map[string]Beat{id: {At: moment(t, b.At), Figures: object(t, b.Figures)}}
	entry := withBeats([]Entry{{ID: id, Status: OK}}, beats, moment(t, b.Now), pytime.MustZone(b.Zone))[0]
	return b.of(b.Figures, entry.Status, entry.Detail)
}

func TestTheTraderIsJudgedByWhatItSays(t *testing.T) {
	reference.Each(t, "trader", func(c beaten) error { return c.judged(t, "trader") })
}

func TestThePositionMonitorIsJudgedByWhatItSays(t *testing.T) {
	reference.Each(t, "position_monitor", func(c beaten) error { return c.judged(t, "position_monitor") }, reference.Renamed{
		Was: "the Capital.com feed records none for the one indice the trader takes", Is: "the Capital.com feed does not record the one the trader takes"})
}

func TestAMonitorNobodyCanAskAnythingStaysDown(t *testing.T) {
	now := time.Now()
	entries := []Entry{positionMonitor.is(Down, "No consumer on trading-ops"), telegram.is(OK, "Consuming telegram_channel")}
	judged := withBeats(entries, map[string]Beat{positionMonitor.ID: {At: now}, telegram.ID: {At: now}}, now, time.UTC)
	for i := range entries {
		if judged[i] != entries[i] {
			t.Errorf("%v became %v", entries[i], judged[i])
		}
	}
}
