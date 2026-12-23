// Package providers is where the prices WATA keeps come from and what each holds, for the Data pages: Saxo's, what the
// price recorder writes in PostgreSQL; Dukascopy's, days of ten-second bars in files; Capital.com's, what its feed
// writes in PostgreSQL and says live.
package providers

import (
	"regexp"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history/fetch"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// The providers.
const (
	Saxo      = "saxo"
	Dukascopy = "dukascopy"
	Capital   = "capital"
)

// What became of an asset.
const (
	Recording  = "recording"  // in the recorder's set at one of its last refreshes
	Ended      = "ended"      // no longer recorded: knocked out, dropped from the set, or the recorder stopped
	Downloaded = "downloaded" // days fetched, as many as there are files
)

// Entry is a provider as the catalogue names it.
type Entry struct {
	ID, Name, Kind string
	Available      bool
	Description    string
}

// Object is the entry as the console is given it.
func (e Entry) Object() *pyjson.Object {
	return pyjson.Obj("id", e.ID, "name", e.Name, "kind", e.Kind, "available", e.Available, "description", e.Description)
}

// Catalog are the providers WATA has.
var Catalog = []Entry{
	{Saxo, "Saxo Bank", "live", true, "The turbos and their index, recorded from Saxo's stream every ten seconds by the price recorder."},
	{Dukascopy, "Dukascopy", "download", true, "Index history downloaded from Dukascopy's public tick files, as ten-second bars: what backtests run on."},
	{Capital, "Capital.com", "live", true, "The Nasdaq 100 as TradingView's Capital.com chart shows it: streamed live, recorded every ten seconds with Capital.com's own volume of each minute, and kept a file a day for backtests."},
}

const (
	// MostAssets is how many are listed at once: the recorder keeps every turbo it ever followed.
	MostAssets = 5000
	// HistoryMostDays is the longest period read from Dukascopy's files at once: each view parses its days again.
	HistoryMostDays = 31
	// StatisticsMostDays is the longest period of statistics, which read every ten-second bar of it.
	StatisticsMostDays = 31

	capitalAssetType = "Capital.com"
	// The feed writes its state every ten seconds, and every minute while it is idle.
	capitalStateFresh = 90 * time.Second
)

// SeenWindows are how far back the list of assets goes, in days of the trading timezone; -1 is all time.
var SeenWindows = map[string]int{"all": -1, "30d": 30, "7d": 7, "today": 0}

// IndexAssetTypes are what an index can be at Saxo: those the recorder looks for one under.
var IndexAssetTypes = []string{"StockIndex", "CfdOnIndex"}

var (
	saxoKey = regexp.MustCompile(`^[1-9][0-9]{0,9}\n?$`)
	// Capital.com's name of an instrument, as the feed accepts it.
	capitalKey   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_.]{0,63}\n?$`)
	labelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}\n?$`)
)

// Ref names an asset on the pages: its provider and its key there.
func Ref(provider, key string) string { return provider + "/" + key }

// SaxoID is the recorder's id of an instrument, from the key of its address; checked before any query.
func SaxoID(key string) (int64, error) {
	if !saxoKey.MatchString(key) {
		return 0, refuse.NotFoundf("No recorded instrument %s", pytext.Repr(key))
	}
	return strconv.ParseInt(pytext.Strip(key), 10, 64)
}

// CapitalEpic is an epic from the key of an address; checked before any query.
func CapitalEpic(key string) (string, error) {
	if !capitalKey.MatchString(key) {
		return "", refuse.NotFoundf("No Capital.com instrument %s", pytext.Repr(key))
	}
	return key, nil
}

// Label is a Dukascopy label from the key of an address; checked before any path is built from it.
func Label(key string) (string, error) {
	if !labelPattern.MatchString(key) {
		return "", refuse.NotFoundf("No Dukascopy history %s", pytext.Repr(key))
	}
	return key, nil
}

// Checked refuses a provider WATA has not.
func Checked(provider string) (string, error) {
	for _, entry := range Catalog {
		if entry.ID == provider && entry.Available {
			return provider, nil
		}
	}
	return "", refuse.NotFoundf("No provider %s", pytext.Repr(provider))
}

// tickOf is one step of a price with so many decimals, nil when they are not known.
func tickOf(decimals any) any {
	n, is := pyjson.Whole(decimals)
	if !is {
		return nil
	}
	return bars.Tick(int(n))
}

// SaxoAsset is a recorded instrument as an asset: its row, and the name the pages give it. The recorder keeps no
// decimals of an instrument: its tick is read from its last quotes.
func SaxoAsset(instrument *pyjson.Object) *pyjson.Object {
	var quotes []float64
	for _, name := range []string{"last_bid", "last_ask"} {
		if quote, is := pyjson.Real(instrument.Get(name)); is {
			quotes = append(quotes, quote)
		}
	}
	var tick any
	if len(quotes) > 0 {
		tick = bars.Tick(bars.Decimals(bars.LeastDecimals, quotes))
	}
	key := pytext.Str(instrument.Get("id"))
	asset := instrument.Clone()
	asset.Set("provider", Saxo).Set("key", key).Set("ref", Ref(Saxo, key)).Set("tick", tick)
	return asset
}

// SaxoStatus is recording while the recorder still names the instrument at its refreshes: it notes when it last did,
// whatever the quotes.
func SaxoStatus(instrument *pyjson.Object, now time.Time, refresh time.Duration) string {
	seen, is := instrument.Get("last_seen_at").(time.Time)
	if is && now.Sub(seen) <= 2*refresh+bars.Seconds*time.Second {
		return Recording
	}
	return Ended
}

// CapitalAsset is an instrument of the feed as an asset: an index, as the Dukascopy histories are, named by its epic. Its
// label is the indice it stands for in WATA's rules.
func CapitalAsset(row *pyjson.Object) *pyjson.Object {
	epic := row.Get("epic")
	description := row.Get("name")
	if !pyjson.Truthy(description) {
		description = epic
	}
	asset := pyjson.Obj(
		"id", row.Get("id"), "uic", nil, "asset_type", capitalAssetType,
		"symbol", epic, "description", description,
		"currency", row.Get("currency"), "role", "underlying", "indice", row.Get("label"),
		"underlying_uic", nil, "direction", nil, "barrier", nil, "issuer", nil,
		"epic", epic, "instrument_type", row.Get("instrument_type"), "decimals", row.Get("decimals"),
		"tick", tickOf(row.Get("decimals")),
		"provider", Capital, "key", epic, "ref", Ref(Capital, pytext.Str(epic)),
	)
	for _, name := range []string{"first_t", "last_t", "last_bid", "last_ask", "first_seen_at", "last_seen_at"} {
		if row.Has(name) {
			asset.Set(name, row.Get(name))
		}
	}
	return asset
}

// CapitalRunning says whether the feed wrote its state lately.
func CapitalRunning(state *health.Sign, now time.Time) bool {
	return state != nil && !state.At.IsZero() && now.Sub(state.At) <= capitalStateFresh
}

// CapitalStatus is recording while the feed runs and follows the instrument.
func CapitalStatus(asset *pyjson.Object, state *health.Sign, now time.Time) string {
	if !CapitalRunning(state, now) {
		return Ended
	}
	switch state.State {
	case "disabled", "no_credentials", "invalid_config":
		return Ended
	}
	instruments, _ := state.Figures.Get("instruments").([]any)
	for _, one := range instruments {
		if followed, is := one.(*pyjson.Object); is && pyjson.Equal(followed.Get("epic"), asset.Get("epic")) {
			return Recording
		}
	}
	if len(instruments) > 0 && asset.Get("epic") == nil {
		return Recording
	}
	return Ended
}

// RecorderState is the price recorder as the Providers page says it: switched on or off in the configuration as it is on
// the disk now, and what its last line of coverage says (state and detail; running: written lately).
func RecorderState(on bool, state health.Status, detail string, running bool) (health.Status, string) {
	switch {
	case on:
		return state, detail
	case running:
		return health.Warning, "Switched off in the configuration: it records until it is restarted"
	}
	return health.Disabled, "Switched off in the configuration"
}

// HistoryState is the Dukascopy downloads as the page says them, from what is known of them.
func HistoryState(on bool, fetched, keep *pyjson.Object) (health.Status, string) {
	if !on {
		return health.Disabled, "Switched off in the configuration (admin.backtests_enabled)"
	}
	if fetched.Get("state") == "running" {
		label := fetched.Get("label")
		if !pyjson.Truthy(label) {
			label = fetch.DefaultLabel
		}
		return health.OK, "Downloading " + pytext.Str(fetched.Get("from")) + " to " + pytext.Str(fetched.Get("to")) + " (" + pytext.Str(label) + ")"
	}
	switch keep.Get("state") {
	case "backing_off":
		return health.Warning, "Dukascopy stopped answering: the next download waits"
	case "up_to_date", "fetching":
		return health.OK, "Kept up to date"
	case "due", "waiting_for_close", "pausing":
		missing := any(int64(0))
		if keep.Has("missing") {
			missing = keep.Get("missing")
		}
		return health.OK, "Kept up to date: " + pytext.Str(missing) + " day(s) to fetch when the market is closed"
	}
	return health.OK, "Fetched on demand"
}
