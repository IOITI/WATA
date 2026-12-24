package tolive

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func object(t *testing.T, document string) *pyjson.Object {
	t.Helper()
	found, err := pyjson.UnmarshalString(document)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := found.(*pyjson.Object)
	return o
}

const (
	inNewYork = `{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {"timezone": "America/New_York", "trading_start_hour": 2}}], "config": {}}}`
	// What a backtest reads of it, and a run made in the trading timezone, away from the FOMC statements alone.
	live  = `{"market_timezone": "America/New_York", "news_window": false, "news_minutes_before": 5, "news_fomc": false, "news_cpi": false, "news_nfp": false, "news_pce": false}`
	aRun  = `{"settings": {"market_timezone": "trading", "news_window": true, "news_minutes_before": 5, "news_minutes_after": 10, "news_minutes_after_fomc": 60, "news_flatten_minutes_before": 0, "news_fomc": true, "news_cpi": false, "news_nfp": false, "news_pce": false}, "changed": {}}`
	since = `{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 2}}], "config": {}}}`
)

func TestTheHoursAreReadInTheTradingTimezoneAgain(t *testing.T) {
	found := Compare(object(t, aRun), object(t, inNewYork), object(t, live))
	rows := map[string]Row{}
	for _, row := range found.Rows {
		rows[row.Setting] = row
	}
	if note := rows[timezone].Note; note != "The hours are read in the trading timezone again: config.json's key is removed" {
		t.Errorf("said %q", note)
	}
	// One release is enough for the window's rule to be added.
	if row := rows[window]; !row.Applies() || row.Note == "" {
		t.Errorf("the window around the releases: %+v", row)
	}
	placed, err := Apply(object(t, aRun), object(t, inNewYork), object(t, live), []string{timezone})
	if err != nil || text(placed) != text(object(t, since)) {
		t.Errorf("placed %s, %v", text(placed), err)
	}
}

func TestARunsSettingsAreAppliedAsPythonAppliesThem(t *testing.T) {
	reference.Each(t, "apply", func(c struct{ In, Found, Applied string }) error {
		in := object(t, c.In)
		of := func(name string) *pyjson.Object { return in.Get(name).(*pyjson.Object) }
		before := text(of("config"))
		found := Compare(of("run"), of("config"), of("live"))
		if got := text(found.Object()); got != c.Found {
			return fmt.Errorf("%s: got %s\nwanted %s", c.In, got, c.Found)
		}
		wanted, err := pyjson.UnmarshalString(c.Applied)
		if err != nil {
			return err
		}
		for _, one := range wanted.([]any) {
			want := one.(*pyjson.Object)
			chosen := []string{}
			for _, name := range want.Get("chosen").([]any) {
				chosen = append(chosen, name.(string))
			}
			got := pyjson.Obj("chosen", chosen)
			placed, err := Apply(of("run"), of("config"), of("live"), chosen)
			var refusal *refuse.Error
			switch {
			case errors.As(err, &refusal):
				got.Set("refused", err.Error())
			case err != nil:
				got.Set("failed", true)
			default:
				sum := sha256.Sum256([]byte(text(placed)))
				got.Set("placed", hex.EncodeToString(sum[:]))
			}
			got.Set("said", Said(found.Rows, chosen))
			if text(got) != text(want) {
				return fmt.Errorf("%s: got %s\nwanted %s\nplaced %s", c.In, text(got), text(want), text(placed))
			}
		}
		if text(of("config")) != before {
			return fmt.Errorf("%s: the configuration given was changed", c.In)
		}
		return nil
	})
}
