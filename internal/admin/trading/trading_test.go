package trading

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/calendar"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// configured is the example's configuration with these rules in the place of its own of their types.
func configured(t *testing.T, rules []any) *config.Config {
	t.Helper()
	example, err := os.ReadFile(filepath.Join("..", "..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	read, err := pyjson.Unmarshal(example)
	if err != nil {
		t.Fatal(err)
	}
	trade := read.(*pyjson.Object).Get("trade").(*pyjson.Object)
	kept := []any{}
	for _, one := range trade.Get("rules").([]any) {
		switch one.(*pyjson.Object).Get("rule_type") {
		case "market_closed_dates", "market_hours", "day_trading", "risk_management", "macro_news":
		default:
			kept = append(kept, one)
		}
	}
	trade.Set("rules", append(kept, rules...))
	c, err := config.New(read.(*pyjson.Object))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTheDayByTheRules(t *testing.T) {
	markettest.Pythons(t)
	written := pyjson.Style{Unicode: true, Default: func(value any) (any, error) {
		if day, is := value.(pytime.Date); is {
			return day.String(), nil
		}
		return pytime.ISO(value.(time.Time)), nil
	}}
	reference.Each(t, "days", func(c struct {
		Rules, Zone, Beats, Answer string
		Now                        reference.Float
		Lost                       *reference.Float
	}) error {
		rules, err := pyjson.UnmarshalString(c.Rules)
		if err != nil {
			return err
		}
		zone, err := pytime.Zone(c.Zone)
		if err != nil {
			return err
		}
		beats, err := pyjson.UnmarshalString(c.Beats)
		if err != nil {
			return err
		}
		p := &Pages{Config: configured(t, rules.([]any)), Zone: zone, Beats: func(context.Context) (map[string]health.Beat, error) {
			heard := map[string]health.Beat{}
			for service, beat := range beats.(*pyjson.Object).All() {
				at, _, err := pytime.Parse(beat.(*pyjson.Object).Get("beat_at").(string))
				if err != nil {
					return nil, err
				}
				figures, _ := beat.(*pyjson.Object).Get("figures").(*pyjson.Object)
				heard[service] = health.Beat{At: at, Figures: figures}
			}
			return heard, nil
		}}
		now := pytime.FromTimestamp(float64(c.Now), time.UTC)
		var lost time.Time
		if c.Lost != nil {
			lost = pytime.FromTimestamp(float64(*c.Lost), time.UTC)
		}
		login, err := p.saxoLogin(t.Context(), now)
		if err != nil {
			return err
		}
		days := calendar.SettingsOf(p.Config, zone)
		day := unusual(&days, now)
		said := string(pyjson.MustMarshal(pyjson.Obj("limits", p.limits(), "market_closed_today", p.closedToday(&days, day, now), "market_day", pyjson.ObjectOrNull(day), "cooldown", p.cooldown(lost, now), "news", p.news(now), "saxo_login", login), written))
		if said != c.Answer {
			return reference.Different(c.Rules, said, c.Answer)
		}
		return nil
	})
}
