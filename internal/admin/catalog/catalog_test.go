package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func said(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true})) }

func digest(value any) string {
	sum := sha256.Sum256([]byte(said(value)))
	return hex.EncodeToString(sum[:])[:16]
}

func parsed(t *testing.T, text string) any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func differs(what, python, ours string) error {
	if python == ours {
		return nil
	}
	return fmt.Errorf("%s: Python says %.300s, Go %.300s", what, python, ours)
}

// since are the parameters that came after the Python, which has none of them.
var since = []string{
	"trade.rules[risk_management].rule_config.size_to_day_loss", "trade.rules[risk_management].rule_config.stop_overshoot_percent",
}

func TestTheCatalogIsPythons(t *testing.T) {
	entries := map[string][]any{}
	whole := &pyjson.Object{}
	for part, value := range Object().All() {
		switch list := value.(type) {
		case []*pyjson.Object:
			for _, one := range list {
				if !slices.Contains(since, one.Text("path")) {
					entries[part] = append(entries[part], one)
				}
			}
		case []any:
			entries[part] = list
		}
		whole.Set(part, len(entries[part]))
	}
	reference.Each(t, "described", func(c struct {
		Part, Name, Digest string
		At                 int
	}) error {
		var entry any = whole
		if c.Part != "" {
			if c.At >= len(entries[c.Part]) {
				return fmt.Errorf("%s has no %s", c.Part, c.Name)
			}
			entry = entries[c.Part][c.At]
		}
		return differs(c.Part+" "+c.Name+" as "+said(entry), c.Digest, digest(entry))
	})
}

func TestWhereAParameterIsSet(t *testing.T) {
	reference.Each(t, "links", func(c struct{ Path, Link, Whole, Source, Kept string }) error {
		if err := differs(c.Path, c.Link, said(Link(c.Path, false))); err != nil {
			return err
		}
		if err := differs(c.Path+", its block", c.Whole, said(Link(c.Path, true))); err != nil {
			return err
		}
		return differs(c.Source, c.Kept, PathOf(c.Source))
	})
}

func TestWhatIsOutOfBounds(t *testing.T) {
	reference.Each(t, "bounds", func(c struct{ Path, Value, Refused string }) error {
		return differs(c.Path+" "+c.Value, c.Refused, Lookup(c.Path).OutOfBounds(parsed(t, c.Value)))
	})
}

func TestWhatChangedBetweenTwoVersions(t *testing.T) {
	reference.Each(t, "changes", func(c struct{ Before, After, Flat, Changes, Impact, Unknown string }) error {
		before, after := parsed(t, c.Before), parsed(t, c.After)
		if err := differs("read flat", c.Flat, digest(Flatten(after))); err != nil {
			return err
		}
		changes := Changes(before, after)
		found := []*pyjson.Object{}
		for _, change := range changes {
			found = append(found, change.Object())
		}
		if err := differs("changes", c.Changes, said(found)); err != nil {
			return err
		}
		if err := differs("impact", c.Impact, said(ImpactOf(changes).Object())); err != nil {
			return err
		}
		return differs("unknown", c.Unknown, said(Unknown(after)))
	})
}

func TestAValuePutInItsPlace(t *testing.T) {
	reference.Each(t, "placed", func(c struct{ Config, Path, Value, After string }) error {
		config := parsed(t, c.Config).(*pyjson.Object)
		if err := Place(config, c.Path, parsed(t, c.Value)); err != nil {
			return err
		}
		return differs(c.Path, c.After, said(config))
	})
	for _, broken := range []string{`{"trade": 5}`, `{"trade": {"rules": 5}}`, `{"trade": {"rules": [{"rule_type": "x", "rule_config": 5}]}}`} {
		if err := Place(parsed(t, broken).(*pyjson.Object), "trade.rules[x].rule_config.y", 1); err == nil {
			t.Errorf("a value was put in %s", broken)
		}
	}
}

func TestWhatWorksAgainstWhat(t *testing.T) {
	reference.Each(t, "warnings", func(c struct {
		Config, Warnings string
		Live             []string
	}) error {
		found := []*pyjson.Object{}
		for _, one := range Warnings(parsed(t, c.Config).(*pyjson.Object), c.Live) {
			found = append(found, one.Object())
		}
		return differs(c.Config, c.Warnings, said(found))
	})
}

func TestOrdersSizedToTheDaysLossThatHoldNothingAreSaid(t *testing.T) {
	const from = `{"trade": {"rules": [{"rule_type": "day_trading", "rule_config": {%s}}, {"rule_type": "risk_management", "rule_config": {%s}}],
		"config": {"position_management": {"performance_thresholds": {"stoploss_percent": -8}}}}}`
	for _, c := range []struct{ day, risk, said string }{
		{`"max_day_loss_percent": -5`, `"size_to_day_loss": false`, ""},
		{`"max_day_loss_percent": -14`, `"size_to_day_loss": true`, ""},
		{`"max_day_loss_percent": -10`, `"size_to_day_loss": true`, ""},
		{`"max_day_loss_percent": -9`, `"size_to_day_loss": true`, "Even the first order of a day would use 90 % of the account at most: a position is " +
			"counted to lose 10 % (its stop and the allowance past it), more than the day may (-9 %)."},
		{`"max_day_loss_percent": -9`, `"size_to_day_loss": true, "stop_overshoot_percent": 1`, ""},
		{`"max_day_loss_percent": -100`, `"size_to_day_loss": true`, "Orders would be sized to the day's loss, and no loss caps the day: they stay whole. " +
			"It needs a loss below which no entry is taken."},
		{`"max_day_loss_percent": 0`, `"size_to_day_loss": true`, "The day may lose nothing (0 %): no order would be bought at all."},
	} {
		text := fmt.Sprintf(from, c.day, c.risk)
		found := ""
		for _, one := range Warnings(parsed(t, text).(*pyjson.Object), nil) {
			if one.Path == "trade.rules[risk_management].rule_config.size_to_day_loss" {
				found += one.Message
			}
		}
		if found != c.said {
			t.Errorf("%s, %s: %q", c.day, c.risk, found)
		}
	}
}
