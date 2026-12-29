package backtests

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	sized   = "20261201-080000-aaaaaa"
	aScript = `{"kind": "pine", "from_rule": {"id": "0123456789ab", "name": "Cross"}, "rule": {"script": {"id": "abcdef012345", "version": 2, "sha256": "00"},
		"libraries": [], "asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "range", "ticks": 60}, "inputs": [{"id": "in_0", "value": 14}], "alerts": []}}`
	aRequest = `{"kind": "run", "from": "2026-11-02", "to": "2026-11-06", "indice": "us100", "name": "Cross", "tags": ["idea"], "source": ` + aScript + `,
		"chart": {"asset": {"provider": "capital", "key": "US100"}, "side": "bid", "bars": {"type": "range", "ticks": 60}}, "changes": {},
		"baseline": {"repetitions": 40, "seed": 7}, "sweep": null, "turbos": "recorded"%s}`
)

// theRuns is a service whose folder holds finished runs, each by its id and what its request says besides.
func theRuns(t *testing.T, queued int, of map[string]string) *Runs {
	t.Helper()
	runs := New(Options{Folder: t.TempDir(), Prices: t.TempDir(), Config: filepath.Join("..", "..", "..", "etc", "config_example.json"), Code: "today",
		Workers: 1, Queued: queued, Longest: 365, Log: slog.New(slog.DiscardHandler), Publish: func(string, *pyjson.Object) {}})
	for id, besides := range of {
		request := besides
		if !strings.HasPrefix(besides, "{") {
			request = strings.Replace(aRequest, "%s", besides, 1)
		}
		keepRun(t, runs, id, "done", request)
	}
	return runs
}

func keepRun(t *testing.T, runs *Runs, id, state, request string) {
	t.Helper()
	folder := filepath.Join(runs.runsRoot(), id)
	if err := os.MkdirAll(filepath.Join(folder, "sources"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"request.json": request, "status.json": `{"state": "` + state + `"}`, "sources/script.pine": "//@version=6\nindicator('Cross')\n",
		"settings.json":  `{"settings": {"signal_delay_seconds": 4, "execution": "measured"}, "changed": {}, "live_before": {}}`,
		"execution.json": `{"order_seconds": [0.4, 0.6]}`, "summary.json": `{"made_with": {"code": "today"}}`,
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func ranges(ticks ...int) []pine.Bars {
	found := make([]pine.Bars, len(ticks))
	for i, one := range ticks {
		found[i] = pine.Bars{Kind: pine.RangeBars, Ticks: one}
	}
	return found
}

// Each size is a run of its own with everything of the base but its bars: its script, inputs, settings, the orders its fills
// are drawn from and the seed of its random entries.
func TestAnotherSizeIsTheSameRunOnOtherBars(t *testing.T) {
	runs := theRuns(t, 10, map[string]string{sized: ""})
	made, err := runs.OtherSizes(sized, append(ranges(30), pine.Bars{Kind: pine.TimeBars, Timeframe: "1"}), By{Maker: "claude"})
	if err != nil || len(made) != 2 {
		t.Fatalf("%v, %v", made, err)
	}
	of, other := folder(filepath.Join(runs.runsRoot(), sized)), folder(filepath.Join(runs.runsRoot(), made[0].Text("id")))
	for _, name := range []string{"settings.json", "execution.json", "sources/script.pine"} {
		if one, two := content(t, of, name), content(t, other, name); one != two && text(read(of.file(name))) != text(read(other.file(name))) {
			t.Errorf("%s is another:\n%s\n%s", name, one, two)
		}
	}
	before, after := of.request(), other.request()
	if got := text(after.Get("baseline")); got != text(before.Get("baseline")) {
		t.Errorf("its random entries are drawn otherwise: %s", got)
	}
	if size := after.In("source").In("rule").In("bars").Get("ticks"); size != int64(30) || after.In("chart").In("bars").Get("ticks") != int64(30) {
		t.Errorf("its bars are %v", size)
	}
	if after.In("source").Has("from_rule") {
		t.Error("it says it is what the rule runs, and could be made its reference")
	}
	if !before.In("source").Has("from_rule") {
		t.Error("the base's own request was changed")
	}
	if after.Get(sizesKey) != sized || after.Get("name") != "R30: Cross" || after.Get("made_by") != "claude" {
		t.Errorf("%s", text(after))
	}
	whole := text(after.In("source").In("rule").Clone().Set("bars", nil))
	if want := text(before.In("source").In("rule").Clone().Set("bars", nil)); whole != want {
		t.Errorf("its rule is %s, not %s", whole, want)
	}
	// A strategy of its own: a run of it is judged and made again as any.
	if one, two := runs.ConfigurationOf(sized), runs.ConfigurationOf(made[0].Text("id")); one == "" || two == "" || one == two {
		t.Errorf("configurations %q and %q", one, two)
	}
}

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func content(t *testing.T, of folder, name string) string {
	t.Helper()
	found, err := os.ReadFile(of.file(name))
	if err != nil {
		t.Fatal(err)
	}
	return string(found)
}

// Those of a family wait in one place of the three an agent has, and there is room for all of them or none is made.
func TestAFamilyWaitsInOnePlace(t *testing.T) {
	runs := theRuns(t, 4, map[string]string{sized: ""})
	if _, err := runs.OtherSizes(sized, ranges(15, 20, 30, 90, 120), By{}); !refuse.Is(err, refuse.NotPossible) {
		t.Errorf("five runs in a line of four: %v", err)
	}
	if ids := runs.IDs(Filter{}); len(ids) != 1 {
		t.Fatalf("some were made all the same: %v", ids)
	}
	if _, err := runs.OtherSizes(sized, ranges(30, 45, 90), By{Maker: "claude"}); err != nil {
		t.Fatal(err)
	}
	if waiting := runs.WaitingOf("claude"); waiting != 1 {
		t.Errorf("%d of its places are taken", waiting)
	}
	if waiting := runs.WaitingOf(""); waiting != 0 {
		t.Errorf("%d of the operator's wait", waiting)
	}
}

func TestOnlyAScriptsOwnRunHasOtherSizes(t *testing.T) {
	const twin, stress, paper, swept, journal = "20261201-080000-bbbbbb", "20261201-080000-cccccc", "20261201-080000-dddddd", "20261201-080000-eeeeee", "20261201-080000-ffffff"
	runs := theRuns(t, 10, map[string]string{
		twin: `, "decomposes": "` + sized + `"`, stress: `, "stress_of": "` + sized + `"`, paper: `, "paper": {"rule": "live", "day": "2026-11-02"}`,
		swept: strings.Replace(strings.Replace(aRequest, "%s", "", 1), `"kind": "run"`, `"kind": "sweep"`, 1), journal: `{"kind": "run", "from": "2026-11-02", "to": "2026-11-06", "source": {"kind": "journal"}}`,
	})
	for _, id := range []string{twin, stress, paper, swept, journal} {
		if made, err := runs.OtherSizes(id, ranges(30), By{}); !refuse.Is(err, refuse.NotPossible) {
			t.Errorf("%s: %v, %v", id, made, err)
		}
	}
}

// A family is the same from any of its runs, a size made again shown by its newest run that is done, and its base again on
// newer code stays its base.
func TestAFamilyIsTheSameFromAnyOfItsRuns(t *testing.T) {
	bars := func(ticks string) string {
		return strings.ReplaceAll(strings.Replace(aRequest, "%s", `, "sizes_of": "`+sized+`"`, 1), `"ticks": 60`, `"ticks": `+ticks)
	}
	const remade, small, again, large, stranger = "20261203-080000-aaaaaa", "20261201-090000-aaaaaa", "20261202-090000-aaaaaa", "20261201-100000-aaaaaa", "20261201-110000-aaaaaa"
	runs := theRuns(t, 10, map[string]string{
		sized: "", remade: `, "remade_from": "` + sized + `"`, small: bars("30"), large: bars("120"), stranger: "",
	})
	keepRun(t, runs, again, "failed", bars("30"))
	for _, id := range []string{sized, remade, small, again, large} {
		base, members, err := runs.Family(id)
		if err != nil || base != remade || !slices.Equal(members, []string{remade, small, large}) {
			t.Errorf("from %s: %s, %v, %v", id, base, members, err)
		}
	}
	if err := runs.Delete(remade); err != nil {
		t.Fatal(err)
	}
	if err := runs.Delete(sized); err != nil {
		t.Fatal(err)
	}
	if base, members, err := runs.Family(large); err != nil || base != "" || !slices.Equal(members, []string{small, large}) {
		t.Errorf("without its base: %q, %v, %v", base, members, err)
	}
}
