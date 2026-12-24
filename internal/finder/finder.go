// Package finder looks for the turbos that can be bought at Saxo: for the watchlist manager, which keeps the best of each
// direction ready, for the trader, which looks itself when the watchlist has none, and for the price recorder, which
// follows all those that could be bought.
//
// A search lists the turbos of an index, the ones nearest to their knock-out level are asked for their quotes, and the one
// to buy is chosen among them by internal/turbo, the rule the backtests share.
package finder

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// mostListed is how many turbos a search asks for at most: the trader looks at the 20 nearest to their level.
	mostListed = 60
	// assetTypes are Saxo's names for what WATA calls a turbo.
	assetTypes = "WarrantKnockOut,WarrantOpenEndKnockOut,MiniFuture,WarrantDoubleKnockOut"
	// What is asked of a turbo: its quote, then how it is traded. The quote comes sooner alone.
	theQuote = "Quote"
	theTerms = "Commissions,DisplayAndFormat,InstrumentPriceDetails"
)

// again is how long the quotes are waited for before they are asked again, when too few of them came.
var again = [...]time.Duration{200 * time.Millisecond, 400 * time.Millisecond}

// Saxo is what is asked of it. A saxo.Client is one.
type Saxo interface {
	Instruments(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error)
	InfoPrices(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error)
	InstrumentDetails(ctx context.Context, account saxo.Account, uic int, assetType string) (*pyjson.Object, error)
}

// Search is which turbos are looked for.
type Search struct {
	Exchange   string
	Underlying any // Saxo's number for the index, a number or a text as config.json has it
	Direction  turbo.Direction
}

// Finder looks for turbos, as one configuration wants them.
type Finder struct {
	saxo     Saxo
	account  saxo.Account
	log      *slog.Logger
	most     any // turbos listed by a search, a number as config.json has it
	attempts int // at having their quotes
	wanted   turbo.Preference
	keeps    bool // what was found is given again for a while
	keptFor  float64

	mu      sync.Mutex
	kept    map[place]found
	details map[instrument]*pyjson.Object
}

// place is a search, as what it found is kept under.
type place struct {
	exchange, underlying string
	direction            turbo.Direction
}

type found struct {
	turbo *pyjson.Object
	at    time.Time
}

type instrument struct {
	uic       int
	assetType string
}

// New is a Finder that asks client, for an account.
func New(c *config.Config, client Saxo, account saxo.Account, log *slog.Logger) *Finder {
	number := func(path string, otherwise int64) pynum.Number {
		if n, is := pyjson.Kept(c.Value("trade.config." + path)); is {
			return n
		}
		return pynum.Whole(otherwise)
	}
	f := &Finder{
		saxo: client, account: account, log: logging.Named(log, "src.trade.async_services"),
		most:     c.Value("trade.config.general.api_limits.top_instruments"),
		attempts: min(c.Whole("trade.config.general.retry_config.max_retries", 3), 3),
		wanted: turbo.Preference{
			MinPrice:  number("turbo_preference.price_range.min", 4),
			MaxPrice:  number("turbo_preference.price_range.max", 15),
			MaxSpread: number("turbo_preference.max_spread_percent", 0),
		},
		keeps:   pyjson.Truthy(c.Value("trade.config.turbo_cache.enabled")),
		keptFor: c.Number("trade.config.turbo_cache.ttl_seconds", 30),
		kept:    map[place]found{},
		details: map[instrument]*pyjson.Object{},
	}
	if most, is := pyjson.Number(f.most); !is || most > mostListed {
		f.most = mostListed
	}
	return f
}

// Find gives the turbo to buy now, asking Saxo; a *NotFound says why there is none. TurboOf reads it.
func (f *Finder) Find(ctx context.Context, s Search) (*pyjson.Object, error) {
	if !f.keeps {
		return f.find(ctx, s)
	}
	at := place{s.Exchange, pytext.ReprOf(s.Underlying), s.Direction}
	f.mu.Lock()
	before, is := f.kept[at]
	f.mu.Unlock()
	if age := time.Since(before.at).Seconds(); is && age < f.keptFor {
		f.log.InfoContext(ctx, "Turbo cache HIT (age="+pynum.Fixed(age, 1)+"s)")
		return before.turbo, nil
	}
	now, err := f.find(ctx, s)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kept[at] = found{now, time.Now()}
	return now, nil
}

func (f *Finder) find(ctx context.Context, s Search) (*pyjson.Object, error) {
	f.log.InfoContext(ctx, "Finding turbos: "+s.String())
	known, nearest, err := f.search(ctx, s)
	if err != nil {
		return nil, err
	}
	rows, err := f.quotes(ctx, s, nearest)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(rows, isQuoted) {
		return nil, noQuotes()
	}
	chosen, err := f.choose(s, rows)
	if err != nil {
		return nil, err
	}
	if !chosen.Has("Uic") {
		return nil, missing("Uic")
	}
	assetType, err := typeOf(chosen)
	if err != nil {
		return nil, err
	}
	// Only the one to buy is asked how it is traded: a trade waits for this.
	told, err := f.infoPrices(ctx, s, assetType, pytext.Str(chosen.Get("Uic")), 1, theTerms)
	if err != nil {
		return nil, err
	}
	terms := (*pyjson.Object)(nil)
	if len(told) > 0 {
		terms = told[0]
	}
	return described(s, chosen, known, terms, Subscribed{})
}

// Candidates are the turbos of a search that could be bought.
type Candidates struct {
	Best   *pyjson.Object   // the one to buy now, nil when there is none
	Rows   []*pyjson.Object // Saxo's row of each: its quote, and how it is traded
	Known  Known
	Groups []Group
}

// Known is how a search lists the turbos, by Saxo's Identifier.
type Known map[int64]Listed

// Listed is a turbo as a search lists it, before its quote is asked for.
type Listed struct {
	Row  *pyjson.Object
	Name message.TurboName
}

// Group is turbos of one asset type: a subscription to their prices takes no other.
type Group struct {
	AssetType string
	UICs      []int
}

// Candidates gives the turbos the trader would choose among now, and the one it would buy. A *NotFound says why there are
// none to choose among.
func (f *Finder) Candidates(ctx context.Context, s Search) (*Candidates, error) {
	f.log.InfoContext(ctx, "Building watchlist candidates: "+s.String())
	known, nearest, err := f.search(ctx, s)
	if err != nil {
		return nil, err
	}
	rows, err := f.quotes(ctx, s, nearest)
	if err != nil {
		return nil, err
	}
	groups, err := grouped(rows)
	if err != nil {
		return nil, err
	}
	if rows, err = f.withTerms(ctx, s, rows, groups); err != nil {
		return nil, err
	}
	best, err := f.Choose(s, rows, known, Subscribed{})
	if none := (*NotFound)(nil); errors.As(err, &none) {
		f.log.InfoContext(ctx, fmt.Sprintf("Watchlist candidates built without an immediately tradable winner for %s/%s: %s",
			pytext.Str(s.Underlying), s.Direction, none))
	} else if err != nil {
		return nil, err
	}
	all := &Candidates{Best: best, Rows: rows, Known: known}
	for _, one := range groups {
		all.Groups = append(all.Groups, Group{one.assetType, one.uics()})
	}
	return all, nil
}

// Details is what Saxo says of how an instrument is traded: the orders it takes, its smallest steps of price. It is asked
// once.
func (f *Finder) Details(ctx context.Context, uic int, assetType string) (*pyjson.Object, error) {
	of := instrument{uic, assetType}
	f.mu.Lock()
	told, is := f.details[of]
	f.mu.Unlock()
	if is {
		return told, nil
	}
	told, err := f.saxo.InstrumentDetails(ctx, f.account, uic, assetType)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.details[of] = told
	return told, nil
}

// String is what is looked for, as the logs say it.
func (s Search) String() string {
	return fmt.Sprintf("Exchange=%s, Underlying=%s, Keywords=%s", s.Exchange, pytext.Str(s.Underlying), s.Direction)
}

// search lists the turbos of an index that bet one way, and gives the few the trader looks at, by asset type.
func (f *Finder) search(ctx context.Context, s Search) (Known, []group, error) {
	query := pyjson.Obj(
		"$top", f.most, "AccountKey", f.account.Key, "ExchangeId", s.Exchange, "Keywords", string(s.Direction),
		"IncludeNonTradable", false, "UnderlyingUics", s.Underlying, "AssetTypes", assetTypes,
	)
	rows, err := f.saxo.Instruments(ctx, query)
	if err != nil {
		return nil, nil, err
	}
	// The account's key goes no further than Saxo: a refusal is written in the journal, said on Telegram and shown by health.
	none := func(reason string) error {
		about := query.Clone()
		about.Delete("AccountKey")
		return &NotFound{reason: reason, about: pytext.ReprOf(about)}
	}
	if len(rows) == 0 {
		return nil, nil, none("No instruments found.")
	}
	var listed []Listed
	known := Known{}
	for _, row := range rows {
		name, is, err := nameIn(valueOr(row, "Description", ""))
		if err != nil {
			return nil, nil, err
		}
		if !is {
			continue
		}
		one := Listed{row, name}
		listed = append(listed, one)
		if id, is := pyjson.Whole(row.Get("Identifier")); is {
			known[id] = one
		}
	}
	if len(listed) == 0 {
		return nil, nil, none("No instruments with parsable descriptions.")
	}
	var nearest []*pyjson.Object
	for _, one := range turbo.Nearest(listed, s.Direction, Listed.level) {
		nearest = append(nearest, one.Row)
	}
	groups, err := grouped(nearest)
	return known, groups, err
}

// level is the one the turbo is knocked out at, by its name.
func (l Listed) level() float64 {
	level, _ := strconv.ParseFloat(l.Name.Level, 64) // digits, with a point at most
	return level
}

// quotes asks for the quotes of turbos, again when more than half of those Saxo quotes come without a bid and none can be
// bought: just after the turbos open, Saxo has not all of them yet.
func (f *Finder) quotes(ctx context.Context, s Search, groups []group) ([]*pyjson.Object, error) {
	for attempt := 1; attempt <= f.attempts; attempt++ {
		rows, err := f.together(ctx, s, groups, "Identifier", theQuote, "InfoPrices group failed: ")
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(rows, f.wants) {
			return rows, nil
		}
		quoted, without := 0, 0
		for _, row := range rows {
			if isQuoted(row) {
				quoted++
				if !row.In("Quote").Has("Bid") {
					without++
				}
			}
		}
		percent := float64(without) / float64(quoted) * 100
		switch {
		case len(rows) == 0:
			f.log.WarnContext(ctx, fmt.Sprintf("No InfoPrice data (attempt %d/%d)", attempt, f.attempts))
		case quoted == 0 || percent <= 50:
			return rows, nil
		default:
			f.log.WarnContext(ctx, fmt.Sprintf("%s%% missing Bid (attempt %d/%d)", pynum.Fixed(percent, 1), attempt, f.attempts))
		}
		if attempt < f.attempts {
			if err := pause.For(ctx, again[attempt-1]); err != nil {
				return nil, err
			}
		}
	}
	return nil, noQuotes()
}

func isQuoted(row *pyjson.Object) bool { return row.Has("Quote") }

// wants says whether a turbo can be bought now, at a price the operator wants.
func (f *Finder) wants(row *pyjson.Object) bool {
	now := saxo.PricesOf(row)
	return now.Open() && f.wanted.InRange(now.Bid)
}

// InBand says whether a bid is one the operator buys turbos at.
func (f *Finder) InBand(bid float64) bool { return f.wanted.InRange(bid) }

// withTerms gives rows with how each turbo is traded beside its quote. What Saxo does not say, or refuses, is left out.
func (f *Finder) withTerms(ctx context.Context, s Search, rows []*pyjson.Object, groups []group) ([]*pyjson.Object, error) {
	told, err := f.together(ctx, s, groups, "Uic", theTerms, "Failed to load candidate details: ")
	if err != nil {
		return nil, err
	}
	terms := map[int64]*pyjson.Object{}
	for _, row := range told {
		if uic, is := pyjson.Whole(row.Get("Uic")); is {
			terms[uic] = row
		}
	}
	whole := make([]*pyjson.Object, len(rows))
	for i, row := range rows {
		whole[i] = row.Clone()
		uic, is := pyjson.Whole(row.Get("Uic"))
		if !is {
			continue
		}
		for _, key := range [...]string{"DisplayAndFormat", "Commissions", "InstrumentPriceDetails"} {
			if value := terms[uic].Get(key); pyjson.Truthy(value) {
				whole[i].Set(key, value)
			}
		}
	}
	return whole, nil
}

// together asks for something of each group at once, and gives the rows that came, in the groups' order. A group whose
// request failed is said, and left out.
func (f *Finder) together(ctx context.Context, s Search, groups []group, id, fields, failed string) ([]*pyjson.Object, error) {
	numbers := make([]string, len(groups))
	for i, one := range groups {
		var err error
		if numbers[i], err = one.numbers(id); err != nil {
			return nil, err
		}
	}
	rows, errs := make([][]*pyjson.Object, len(groups)), make([]error, len(groups))
	var asked sync.WaitGroup
	for i, one := range groups {
		asked.Go(func() {
			errs[i] = fault.Try(func() (err error) {
				rows[i], err = f.infoPrices(ctx, s, one.assetType, numbers[i], len(one.rows), fields)
				return err
			})
		})
	}
	asked.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, err := range errs {
		if err != nil {
			f.log.WarnContext(ctx, failed+err.Error())
		}
	}
	return slices.Concat(rows...), nil
}

// infoPrices asks Saxo for some fields of turbos of one type, named by their numbers: three times, a second apart, when
// the request fails on its way.
func (f *Finder) infoPrices(ctx context.Context, s Search, assetType, numbers string, most int, fields string) ([]*pyjson.Object, error) {
	query := pyjson.Obj(
		"$top", most, "AccountKey", f.account.Key, "ExchangeId", s.Exchange, "FieldGroups", fields, "Uics", numbers, "AssetType", assetType,
	)
	for attempt := 1; ; attempt++ {
		rows, err := f.saxo.InfoPrices(ctx, query)
		if attempt == 3 || err == nil || saxo.Kind(err) != saxo.KindFailed {
			return rows, err
		}
		if err := pause.For(ctx, time.Second); err != nil {
			return nil, err
		}
	}
}

// group is turbos of one asset type, which Saxo is asked about together.
type group struct {
	assetType string
	rows      []*pyjson.Object
}

// grouped sorts rows by asset type, in the order the types come.
func grouped(rows []*pyjson.Object) ([]group, error) {
	var groups []group
	for _, row := range rows {
		assetType, err := typeOf(row)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(groups, func(g group) bool { return g.assetType == assetType })
		if at < 0 {
			at = len(groups)
			groups = append(groups, group{assetType: assetType})
		}
		groups[at].rows = append(groups[at].rows, row)
	}
	return groups, nil
}

func typeOf(row *pyjson.Object) (string, error) {
	assetType, is := row.Get("AssetType").(string)
	if !is {
		return "", missing("AssetType")
	}
	return assetType, nil
}

// numbers are the turbos' own, as a query lists them: their Uic, of those that have one, or the Identifier a search gives.
func (g group) numbers(key string) (string, error) {
	var numbers []string
	for _, row := range g.rows {
		number := row.Get(key)
		if key == "Uic" && number == nil {
			continue
		}
		if !row.Has(key) {
			return "", missing(key)
		}
		numbers = append(numbers, pytext.Str(number))
	}
	return strings.Join(numbers, ","), nil
}

func (g group) uics() []int {
	var uics []int
	for _, row := range g.rows {
		if uic, is := pyjson.Whole(row.Get("Uic")); is {
			uics = append(uics, int(uic))
		}
	}
	return uics
}
