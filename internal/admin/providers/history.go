package providers

import (
	"compress/gzip"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/history/fetch"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	registryFile = "instruments.json"
	suffix       = ".csv.gz"
)

// Symbol is an instrument of Dukascopy that can be fetched: its name there, and the label its files are kept under.
type Symbol struct{ Symbol, Label, Name, Currency string }

// Symbols are the index CFDs of Dukascopy whose prices the downloader decodes as they are, in thousandths: a symbol quoted
// otherwise would be written ten or a hundred times off. Each was listed once a day of it was written and its level
// checked. The first is the Nasdaq, built in.
var Symbols = []Symbol{
	{fetch.Symbol, fetch.DefaultLabel, "US Tech 100", "USD"},
	{"USA500IDXUSD", "us500", "US 500", "USD"},
	{"DEUIDXEUR", "de40", "Germany 40", "EUR"},
}

func symbolOf(name any) (Symbol, bool) {
	for _, one := range Symbols {
		if name == one.Symbol {
			return one, true
		}
	}
	return Symbol{}, false
}

// History is what was fetched from Dukascopy under the folder of WATA's prices: the instruments that can be fetched (the
// Nasdaq, built in, and those added), and the days of bars of each label.
type History struct {
	root string
	days *history.Dukascopy

	mu sync.Mutex // one change of the registry at a time
}

// NewHistory is what is kept under a folder of prices.
func NewHistory(root string) *History { return &History{root: root, days: history.NewDukascopy(root)} }

// Root is the folder of WATA's prices.
func (h *History) Root() string { return h.root }

func (h *History) source(label string) fetch.Source { return fetch.Source{Root: h.root, Label: label} }

func (h *History) registry() string { return filepath.Join(h.root, Dukascopy, registryFile) }

type added struct{ symbol, label string }

// added are the instruments added, as kept: what is not one of the symbols offered is passed over.
func (h *History) added() []added {
	content, err := jsonfile.Object(h.registry())
	if err != nil {
		return nil //nolint:nilerr // none to speak of, as Python
	}
	entries, _ := content.Get("instruments").([]any)
	labels, symbols := map[string]bool{Symbols[0].Label: true}, map[string]bool{Symbols[0].Symbol: true}
	var found []added
	for _, one := range entries {
		entry, is := one.(*pyjson.Object)
		if !is {
			continue
		}
		known, offered := symbolOf(entry.Get("symbol"))
		label, text := entry.Get("label").(string)
		if offered && !symbols[known.Symbol] && text && labelPattern.MatchString(label) && !labels[label] {
			labels[label], symbols[known.Symbol] = true, true
			found = append(found, added{known.Symbol, label})
		}
	}
	return found
}

func described(one added, builtIn bool) *pyjson.Object {
	known, _ := symbolOf(one.symbol)
	return pyjson.Obj("symbol", one.symbol, "label", one.label, "name", known.Name, "currency", known.Currency, "built_in", builtIn)
}

// Instruments are those that can be fetched: the built-in one first, then those added in the order they were.
func (h *History) Instruments() []*pyjson.Object {
	found := []*pyjson.Object{described(added{Symbols[0].Symbol, Symbols[0].Label}, true)}
	for _, one := range h.added() {
		found = append(found, described(one, false))
	}
	return found
}

// SymbolOf is the symbol fetched for a label; ok is false when the label is not one of the instruments.
func (h *History) SymbolOf(label string) (string, bool) {
	for _, entry := range h.Instruments() {
		if entry.Get("label") == label {
			return pytext.Str(entry.Get("symbol")), true
		}
	}
	return "", false
}

// Offered are the symbols that can still be added.
func (h *History) Offered() []*pyjson.Object {
	taken := map[any]bool{}
	for _, entry := range h.Instruments() {
		taken[entry.Get("symbol")] = true
	}
	found := []*pyjson.Object{}
	for _, one := range Symbols {
		if !taken[one.Symbol] {
			found = append(found, pyjson.Obj("symbol", one.Symbol, "label", one.Label, "name", one.Name, "currency", one.Currency))
		}
	}
	return found
}

// Add offers a symbol for fetching under a label. A label is where the files go: two instruments under one label would
// write over each other's days, and one more under the Nasdaq's would overwrite what every backtest reads.
func (h *History) Add(symbol, label string) (*pyjson.Object, error) {
	if _, offered := symbolOf(symbol); !offered {
		return nil, refuse.Invalidf("%s is not one of the Dukascopy instruments that can be fetched", pytext.Repr(symbol))
	}
	if !labelPattern.MatchString(label) {
		return nil, refuse.Invalidf("A label is up to 32 lower-case letters, digits, '-' or '_', starting with a letter or a digit")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, entry := range h.Instruments() {
		if entry.Get("symbol") == symbol {
			return nil, refuse.Invalidf("%s is already fetched", symbol)
		}
	}
	for _, entry := range h.Instruments() {
		if entry.Get("label") == label {
			return nil, refuse.Invalidf("The label %s is already taken", pytext.Repr(label))
		}
	}
	if about, err := os.Stat(h.source(label).BarsFolder()); err == nil && about.IsDir() {
		kept, err := h.fileSymbol(label)
		if err != nil {
			return nil, err
		}
		if kept != nil && kept != symbol {
			return nil, refuse.Invalidf("Bars of another instrument are already kept under %s", pytext.Repr(label))
		}
	}
	if err := h.write(append(h.added(), added{symbol, label})); err != nil {
		return nil, err
	}
	return described(added{symbol, label}, false), nil
}

// Remove stops offering a label for fetching. Its days stay, and so does its asset.
func (h *History) Remove(label string) error {
	if label == Symbols[0].Label {
		return refuse.Invalidf("The Nasdaq history is what backtests run on: it cannot be removed")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	all := h.added()
	kept := slices.DeleteFunc(slices.Clone(all), func(one added) bool { return one.label == label })
	if len(kept) == len(all) {
		return refuse.NotFoundf("No Dukascopy instrument %s", pytext.Repr(label))
	}
	return h.write(kept)
}

func (h *History) write(entries []added) error {
	listed := make([]any, len(entries))
	for i, one := range entries {
		listed[i] = pyjson.Obj("symbol", one.symbol, "label", one.label)
	}
	if err := os.MkdirAll(filepath.Dir(h.registry()), 0o777); err != nil { //nolint:gosec // as Python makes them
		return err
	}
	return jsonfile.Write(h.registry(), pyjson.Obj("instruments", listed), pyjson.Style{Indent: 2})
}

// Labels are those that have a folder of bars, whether or not they can still be fetched.
func (h *History) Labels() []string {
	entries, err := os.ReadDir(filepath.Join(h.root, Dukascopy, "bars"))
	if err != nil {
		return nil //nolint:nilerr // none to speak of, as Python
	}
	var found []string
	for _, entry := range entries {
		if labelPattern.MatchString(entry.Name()) && len(h.Days(entry.Name())) > 0 {
			found = append(found, entry.Name())
		}
	}
	slices.Sort(found)
	return found
}

// Days are the UTC days of a label that have a file of bars, oldest first.
func (h *History) Days(label string) []pytime.Date {
	entries, err := os.ReadDir(h.source(label).BarsFolder())
	if err != nil {
		return nil //nolint:nilerr // none to speak of, as Python
	}
	var days []pytime.Date
	for _, entry := range entries {
		name, is := strings.CutSuffix(entry.Name(), suffix)
		if !is {
			continue
		}
		if day, err := pytime.ParseDate(name); err == nil {
			days = append(days, day)
		}
	}
	slices.SortFunc(days, pytime.Date.Compare)
	return days
}

// Size is the bytes of a label's files of bars.
func (h *History) Size(label string) int64 {
	var total int64
	for _, day := range h.Days(label) {
		if about, err := os.Stat(h.source(label).DayPath(day)); err == nil {
			total += about.Size()
		}
	}
	return total
}

// Rows are the ten-second bars of a label that begin in [start, end), oldest first. They are not to be changed.
func (h *History) Rows(label string, start, end time.Time) (bars.Rows, error) {
	return h.days.Bars(label, start.Unix(), end.Unix())
}

// fileDescription is what a file of bars says of its instrument, in its first row: nil where it says nothing.
func fileDescription(path string) (symbol, description any, err error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = file.Close() }()
	content, err := gzip.NewReader(file)
	if err != nil {
		return nil, nil, err
	}
	rows := csv.NewReader(content)
	rows.FieldsPerRecord = -1
	header, err := rows.Read()
	if errors.Is(err, io.EOF) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	row, err := rows.Read()
	if errors.Is(err, io.EOF) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	said := func(name string) any {
		if i := slices.Index(header, name); i >= 0 && i < len(row) && row[i] != "" {
			return row[i]
		}
		return nil
	}
	return said("symbol"), said("description"), nil
}

func (h *History) fileSymbol(label string) (any, error) {
	days := h.Days(label)
	if len(days) == 0 {
		return nil, nil
	}
	symbol, _, err := fileDescription(h.source(label).DayPath(days[0]))
	return symbol, err
}

func (h *History) day(label string, day pytime.Date) (bars.Rows, error) {
	start := day.At(0, 0, 0, time.UTC)
	return h.Rows(label, start, start.Add(24*time.Hour))
}

// Asset is a label as an asset of the pages, with its first and last bar; nil without a day of bars. Its first and last
// days are those of its files, days of UTC as they are fetched: east of UTC, the last hours of the last one fall on the
// next day of the trading timezone, which is not the day to open it on.
func (h *History) Asset(label string) (*pyjson.Object, error) {
	days := h.Days(label)
	if len(days) == 0 {
		return nil, nil
	}
	first, err := h.day(label, days[0])
	if err != nil {
		return nil, err
	}
	last, err := h.day(label, days[len(days)-1])
	if err != nil || first.Len() == 0 || last.Len() == 0 {
		return nil, err
	}
	symbol, description, err := fileDescription(h.source(label).DayPath(days[len(days)-1]))
	if err != nil {
		return nil, err
	}
	var currency any
	if known, is := symbolOf(symbol); is {
		description, currency = known.Name+" (Dukascopy)", known.Currency
	}
	// Read from its prices as the replay reads them: Dukascopy quotes thousandths, a tick of 0.001.
	decimals := bars.Decimals(bars.LeastDecimals, last.Bid.Close[:min(last.Len(), 2000)])
	lastAsk := any(last.Ask.Close[last.Len()-1])
	if bars.IsMissing(last.Ask.Close[last.Len()-1]) {
		lastAsk = nil
	}
	return pyjson.Obj(
		"id", nil, "uic", nil, "asset_type", "Dukascopy",
		"symbol", symbol, "description", description, "currency", currency,
		"role", "underlying", "indice", label, "underlying_uic", nil,
		"direction", nil, "barrier", nil, "issuer", nil,
		"first_t", first.Start[0], "last_t", last.Start[last.Len()-1],
		"last_bid", last.Bid.Close[last.Len()-1], "last_ask", lastAsk,
		"decimals", decimals, "tick", bars.Tick(decimals),
		"days", len(days), "first_day", days[0].String(), "last_day", days[len(days)-1].String(),
		"provider", Dukascopy, "key", label, "ref", Ref(Dukascopy, label),
		"status", Downloaded,
	), nil
}
