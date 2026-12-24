package tools

// Data: the assets WATA has prices of, what was recorded day by day, bars, the signals it received, its real trades, one
// of its positions whole, what its orders cost and what Saxo refused. Read only; the lock box's days are refused; never an
// order's body nor an account.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Records are what WATA wrote of its signals, its orders and its positions.
type Records interface {
	Received(ctx context.Context, days book.Days) ([]*pyjson.Object, error)
	Raised(ctx context.Context, rule string, days book.Days, most int) ([]*pyjson.Object, error)
	ClosedPositions(ctx context.Context, days book.Days) ([]*pyjson.Object, error)
	Position(ctx context.Context, id string) (*book.Position, error)
	Attempts(ctx context.Context, days book.Days) ([]*pyjson.Object, error)
	Listened(ctx context.Context, first, last pytime.Date) (map[pytime.Date]int64, error)
}

// Assets are the assets whose prices are kept in the database, and the bars of any.
type Assets interface {
	RecordedAssets(ctx context.Context, most int) ([]*pyjson.Object, error)
	CapitalAssets(ctx context.Context) ([]*pyjson.Object, error)
	BarsWithin(ctx context.Context, provider, key string, from, to *pytime.Date, interval int64, most int) (*pyjson.Object, error)
}

// History is Dukascopy's history, kept in files.
type History interface {
	Labels() []string
	Asset(label string) (*pyjson.Object, error)
	Days(label string) []pytime.Date
}

// Coverer says what was recorded on each day of a period.
type Coverer interface {
	Coverage(ctx context.Context, asked backtests.Period) (*pyjson.Object, error)
}

// Executed is what WATA's orders took and cost.
type Executed interface {
	Execution(ctx context.Context, from, to *pytime.Date) (*pyjson.Object, error)
}

// Ledger is what the real trades lost between their signal and their fills.
type Ledger func(ctx context.Context, from, to *pytime.Date) (*ledger.Ledger, error)

const (
	// The days a question on the signals or the trades may cover.
	mostDataDays = 92
	// Bars as CSV, for a file on the Mac: a week of ten-second bars (about 60,000 rows, 6 MB) at a call, under the
	// 16 MiB Claude Code reads of an answer.
	mostCSVDays = 7
	mostCSVBars = 70_000
	barsChars   = 8_000_000
	// The Saxo instruments looked at at most to list them (indexes and turbos).
	mostSaxoAssets = 5000
)

// What a run of refusals says of each of its requests: its attempts are counted, the requests themselves left out.
var runFields = []string{"purpose", "position_id", "signal_uuid", "action", "reason", "instrument_name", "buy_sell",
	"order_amount", "instrument_price", "first_at", "last_at", "count", "outcome", "http_status",
	"error_code", "error_message", "answers", "followed_by"}

// assetLine is an asset in a few fields: what a tool is told of it, and its ref to name it with.
func assetLine(asset *pyjson.Object) *pyjson.Object {
	name := asset.Get("description")
	if !pyjson.Truthy(name) {
		name = asset.Get("symbol")
	}
	// tick is what R<ticks> is counted in: 0.1 on Capital.com's US100 (R60 is 6 points), 0.001 on Dukascopy's.
	line := pyjson.Obj("ref", asset.Get("ref"), "name", name, "role", asset.Get("role"), "indice", asset.Get("indice"),
		"first", isoMoment(asset.Get("first_t")), "last", isoMoment(asset.Get("last_t")), "tick", asset.Get("tick"))
	if asset.Get("role") == "turbo" {
		line.Set("direction", asset.Get("direction")).Set("barrier", asset.Get("barrier")).Set("issuer", asset.Get("issuer"))
	}
	if days := asset.Get("days"); days != nil {
		line.Set("days", days)
	}
	return line
}

func checkFormat(format string) error {
	if format != "json" && format != "csv" {
		return refuse.NotPossiblef("format is json or csv")
	}
	return nil
}

// cells are the rows' values under some columns.
func cells(columns []string, rows []any) [][]any {
	table := make([][]any, len(rows))
	for i, row := range rows {
		object, _ := row.(*pyjson.Object)
		table[i] = make([]any, len(columns))
		for j, column := range columns {
			table[i][j] = object.Get(column)
		}
	}
	return table
}

func picked(object *pyjson.Object, fields []string) *pyjson.Object {
	chosen := &pyjson.Object{}
	for _, field := range fields {
		chosen.Set(field, object.Get(field))
	}
	return chosen
}

// count adds one to a tally that keeps the order its names came in.
func count(tally *pyjson.Object, name string) {
	n, _ := tally.Get(name).(int)
	tally.Set(name, n+1)
}

func (r *Research) data() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "data_assets", Run: r.dataAssets},
		{Name: "data_coverage", Run: r.dataCoverage},
		{Name: "data_bars", Export: true, Chars: barsChars, Run: r.dataBars},
		{Name: "data_signals", Export: true, Run: r.dataSignals},
		{Name: "data_trades", Export: true, Run: r.dataTrades},
		{Name: "data_execution", Run: r.dataExecution},
		{Name: "data_position", Run: r.dataPosition},
		{Name: "data_orders", Run: r.dataOrders},
	}
}

func (r *Research) dataAssets(ctx context.Context, a *pyjson.Object) (any, error) {
	provider := a.Text("provider")
	if !slices.Contains([]string{"", providers.Saxo, providers.Capital, providers.Dukascopy}, provider) {
		return nil, refuse.NotPossiblef(`provider is "", saxo, capital or dukascopy`)
	}
	var items []*pyjson.Object
	turbos := 0
	if provider == "" || provider == providers.Capital {
		rows, err := r.Assets.CapitalAssets(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			items = append(items, assetLine(providers.CapitalAsset(row)))
		}
	}
	if (provider == "" || provider == providers.Dukascopy) && r.History != nil {
		for _, label := range r.History.Labels() {
			asset, err := r.History.Asset(label)
			if err != nil {
				return nil, err
			}
			if asset != nil {
				items = append(items, assetLine(asset))
			}
		}
	}
	if provider == "" || provider == providers.Saxo {
		rows, err := r.Assets.RecordedAssets(ctx, mostSaxoAssets)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.Get("role") == "turbo" && provider == "" {
				turbos++
				continue
			}
			items = append(items, assetLine(providers.SaxoAsset(row)))
		}
	}
	answer, err := pageOf(items, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	if provider == "" {
		answer.Set("saxo_turbos", turbos)
	}
	return compacted(answer), nil
}

var errNoBacktests = refuse.NotPossiblef("Backtests are switched off in the configuration (admin.backtests_enabled)")

func (r *Research) dataCoverage(ctx context.Context, a *pyjson.Object) (any, error) {
	source := a.Text("source")
	if source != "pine" && source != "journal" {
		return nil, refuse.NotPossiblef("source is pine or journal")
	}
	if r.Coverage == nil {
		return nil, errNoBacktests
	}
	first, last := day(a, "start_day"), day(a, "end_day")
	found, err := r.Coverage.Coverage(ctx, backtests.Period{First: *first, Last: *last, Indice: a.Text("indice"), Asset: a.Text("asset"), Source: source})
	if err != nil {
		return nil, err
	}
	return compacted(found), nil
}

func (r *Research) dataBars(ctx context.Context, a *pyjson.Object) (any, error) {
	format := a.Text("format")
	if err := checkFormat(format); err != nil {
		return nil, err
	}
	longest, most := mostDataDays, bars.MostBars
	if format == "csv" {
		longest, most = mostCSVDays, mostCSVBars
	}
	first, last, err := periodOf(*day(a, "start_day"), day(a, "end_day"), longest)
	if err != nil {
		return nil, err
	}
	if err := refuseLockBox(r.Journal, first, last); err != nil {
		return nil, err
	}
	provider, key, _ := strings.Cut(a.Text("asset"), "/")
	interval := whole(a, "interval_seconds")
	if !bars.Served(interval) {
		return nil, refuse.Invalidf("The interval is a whole number of seconds from %d to %d", bars.Seconds, bars.LongestInterval)
	}
	found, err := r.Assets.BarsWithin(ctx, provider, key, &first, &last, interval, most)
	if err != nil {
		return nil, err
	}
	rows := found.List("bars")
	columns, _ := found.Get("columns").([]string)
	if format == "csv" {
		table := make([][]any, len(rows))
		for i, row := range rows {
			table[i], _ = row.([]any)
		}
		return csvText(columns, table), nil
	}
	instrument, _ := found.Get("instrument").(*pyjson.Object)
	return compacted(pyjson.Obj("asset", assetLine(instrument), "from", found.Get("from"), "to", found.Get("to"),
		"interval_seconds", found.Get("interval"), "columns", columns, "bars", rows, "count", len(rows))), nil
}

func (r *Research) dataSignals(ctx context.Context, a *pyjson.Object) (any, error) {
	format := a.Text("format")
	if err := checkFormat(format); err != nil {
		return nil, err
	}
	kind := a.Text("kind")
	if kind != "received" && kind != "engine" {
		return nil, refuse.NotPossiblef("kind is one of received, engine")
	}
	first, last, err := periodOf(*day(a, "start_day"), day(a, "end_day"), mostDataDays)
	if err != nil {
		return nil, err
	}
	if err := refuseLockBox(r.Journal, first, last); err != nil {
		return nil, err
	}
	days := book.Days{From: &first, To: &last}
	var found []*pyjson.Object
	if kind == "received" {
		found, err = r.Records.Received(ctx, days)
	} else {
		found, err = r.Records.Raised(ctx, a.Text("rule_id"), days, 5000)
	}
	if err != nil {
		return nil, err
	}
	rows := compacted(found).([]any)
	if format == "csv" {
		names := map[string]bool{}
		for _, row := range rows {
			for name, value := range row.(*pyjson.Object).All() {
				if _, object := value.(*pyjson.Object); !object {
					names[name] = true
				}
			}
		}
		columns := slices.Sorted(maps.Keys(names))
		return csvText(columns, cells(columns, rows)), nil
	}
	return pageOf(rows, whole(a, "offset"), whole(a, "limit"))
}

func (r *Research) dataTrades(ctx context.Context, a *pyjson.Object) (any, error) {
	format := a.Text("format")
	if err := checkFormat(format); err != nil {
		return nil, err
	}
	first, last, err := periodOf(*day(a, "start_day"), day(a, "end_day"), mostDataDays)
	if err != nil {
		return nil, err
	}
	if err := refuseLockBox(r.Journal, first, last); err != nil {
		return nil, err
	}
	found, err := r.Records.ClosedPositions(ctx, book.Days{From: &first, To: &last})
	if err != nil {
		return nil, err
	}
	rows := compacted(found).([]any)
	if format == "csv" {
		columns := []string{"position_id"}
		if len(rows) > 0 {
			columns = slices.Collect(rows[0].(*pyjson.Object).Keys())
		}
		return csvText(columns, cells(columns, rows)), nil
	}
	reasons := &pyjson.Object{}
	var results []float64
	wins := 0
	for _, one := range rows {
		row := one.(*pyjson.Object)
		reason := row.Get("position_close_reason")
		if !pyjson.Truthy(reason) {
			reason = "unknown"
		}
		count(reasons, pytext.Str(reason))
		if result, is := pyjson.Real(row.Get("position_total_performance_percent")); is {
			results = append(results, result)
			if result > 0 {
				wins++
			}
		}
	}
	var sum any = 0
	if len(results) > 0 {
		sum = pynum.Sum(results)
	}
	answer := pyjson.Obj("summary", compacted(pyjson.Obj("trades", len(rows), "wins", wins, "sum_percent", sum, "close_reasons", reasons)))
	page, err := pageOf(rows, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	return extend(answer, page), nil
}

// extend adds to an object the members of another, as Python's ** does.
func extend(object, more *pyjson.Object) *pyjson.Object {
	for name, value := range more.All() {
		object.Set(name, value)
	}
	return object
}

func (r *Research) dataExecution(ctx context.Context, a *pyjson.Object) (any, error) {
	part, from, to := a.Text("part"), day(a, "start_day"), day(a, "end_day")
	if part == "orders" {
		if r.Execution == nil {
			return nil, errNoBacktests
		}
		found, err := r.Execution.Execution(ctx, from, to)
		if err != nil {
			return nil, err
		}
		return compacted(found), nil
	}
	if part != "ledger" && part != "trades" {
		return nil, refuse.NotPossiblef(`part is "orders", "ledger" or "trades"`)
	}
	read, err := r.TradeLedger(ctx, from, to)
	if err != nil {
		return nil, err
	}
	if err := refuseLockBox(r.Journal, read.From, read.To); err != nil {
		return nil, err
	}
	found := read.Object()
	trades, _ := found.Get("trades").([]*pyjson.Object)
	found.Delete("trades")
	if part == "ledger" {
		return compacted(found), nil
	}
	page, err := pageOf(trades, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	return compacted(extend(pyjson.Obj("from", found.Get("from"), "to", found.Get("to")), page)), nil
}

func (r *Research) dataPosition(ctx context.Context, a *pyjson.Object) (any, error) {
	id := a.Text("position_id")
	found, err := r.Records.Position(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, refuse.NotPossiblef("WATA has no position %s", id)
	}
	found = found.WithoutBodies()
	if opened, is := found.Row.Get("execution_time_open").(time.Time); is {
		on := pytime.DateOf(opened.UTC())
		if err := refuseLockBox(r.Journal, on, on); err != nil {
			return nil, err
		}
	}
	orders := make([]*pyjson.Object, len(found.Orders))
	for i, order := range found.Orders {
		orders[i] = order.Clone()
		orders[i].Delete("requests")
	}
	refusals := []*pyjson.Object{}
	for _, run := range book.Refusals(found.Requests) {
		refusals = append(refusals, picked(run, runFields))
	}
	return compacted(pyjson.Obj("position", found.Row, "orders", orders, "requests", found.Requests,
		"requests_total", found.RequestsTotal, "refusals", refusals)), nil
}

func (r *Research) dataOrders(ctx context.Context, a *pyjson.Object) (any, error) {
	first, last, err := periodOf(*day(a, "start_day"), day(a, "end_day"), mostDataDays)
	if err != nil {
		return nil, err
	}
	if err := refuseLockBox(r.Journal, first, last); err != nil {
		return nil, err
	}
	rows, err := r.Records.Attempts(ctx, book.Days{From: &first, To: &last})
	if err != nil {
		return nil, err
	}
	placed, refused := 0, 0
	byCode, hours := &pyjson.Object{}, map[string]int{}
	for _, row := range rows {
		if row.Get("operation") != "place" {
			continue
		}
		placed++
		if row.Get("outcome") == "accepted" {
			continue
		}
		refused++
		code := row.Get("error_code")
		for _, other := range []any{row.Get("http_status"), row.Get("outcome"), "unknown"} {
			if !pyjson.Truthy(code) {
				code = other
			}
		}
		count(byCode, pytext.Str(code))
		if asked, is := row.Get("requested_at").(time.Time); is {
			hours[fmt.Sprintf("%02d", asked.In(r.Zone).Hour())]++
		}
	}
	byHour := &pyjson.Object{}
	for _, hour := range slices.Sorted(maps.Keys(hours)) {
		byHour.Set(hour, hours[hour])
	}
	var runs []*pyjson.Object
	for _, run := range book.Refusals(rows) {
		runs = append(runs, picked(run, runFields))
	}
	page, err := pageOf(runs, whole(a, "offset"), whole(a, "limit"))
	if err != nil {
		return nil, err
	}
	summary := pyjson.Obj("requests", len(rows), "orders_placed", placed, "accepted", placed-refused, "refused", refused,
		"refused_by_code", byCode, "refused_by_hour", byHour, "timezone", r.Zone.String())
	return compacted(extend(pyjson.Obj("summary", summary), page)), nil
}
