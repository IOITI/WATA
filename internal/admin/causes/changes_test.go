package causes

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestWhatChangedARule(t *testing.T) {
	changed := []any{pyjson.Obj("what", "script", "before", "v1", "after", "v2")}
	found := OfRule([]any{
		pyjson.Obj("at", "2026-02-05T10:00:00+00:00", "kind", "left_live", "to", "shadow"),
		pyjson.Obj("at", "2026-02-04T10:00:00Z", "kind", "changed_live", "fields", []any{"name"}),
		pyjson.Obj("at", "2026-02-03T10:00:00Z", "kind", "changed_live", "fields", []any{"name", "alerts"}),
		pyjson.Obj("at", "2026-02-02T10:00:00Z", "kind", "live"),
		pyjson.Obj("at", "2026-02-01T10:00:00Z", "kind", "changed", "changes", changed, "live", false),
		pyjson.Obj("at", "2026-01-01T10:00:00Z", "kind", "made"),
		pyjson.Obj("at", nil, "kind", "changed", "changes", changed),
	})
	said := []string{}
	for _, one := range found {
		aside := ""
		if one.Aside {
			aside = " aside"
		}
		said = append(said, one.object().Text("at")+" "+one.Kind+aside)
	}
	want := []string{"2026-02-05T10:00:00+00:00 left_live aside", "2026-02-03T10:00:00+00:00 rule",
		"2026-02-02T10:00:00+00:00 live aside", "2026-02-01T10:00:00+00:00 rule"}
	if len(said) != len(want) {
		t.Fatalf("%q", said)
	}
	for i := range want {
		if said[i] != want[i] {
			t.Errorf("%q is not %q", said[i], want[i])
		}
	}
	if !pyjson.Equal(found[3].Said.Get("changes"), changed) {
		t.Errorf("%v", found[3].Said)
	}
}

func TestASaveIsAChangeByTheSettingsRead(t *testing.T) {
	read := ReadBy([]string{"trade.rules[macro_news]", "trade.config.stoploss_percent"})
	change := func(path string) *pyjson.Object {
		return pyjson.Obj("path", path, "before", 1, "after", 2, "added", false)
	}
	found := OfSettings([]any{
		pyjson.Obj("at", "2026-02-03T10:00:00Z", "by", "somebody", "changes", []any{change("logging.level"), change("trade.config.stoploss_percent")}),
		pyjson.Obj("at", "2026-02-02T10:00:00Z", "changes", []any{change("trade.config.stoploss_percent_of_another")}),
		pyjson.Obj("at", "2026-02-01T10:00:00Z", "changes", []any{change("trade.rules[macro_news].rule_config.minutes_before")}),
		"not a save",
	}, read)
	if len(found) != 2 || found[0].Kind != "settings" || found[0].Aside || found[0].At != 1770112800 {
		t.Fatalf("%+v", found)
	}
	only := []any{pyjson.Obj("what", "trade.config.stoploss_percent", "before", 1, "after", 2)}
	if !pyjson.Equal(found[0].Said, pyjson.Obj("changes", only)) {
		t.Errorf("%s", pyjson.MustMarshal(found[0].Said, pyjson.Style{}))
	}
}
