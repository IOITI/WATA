package prices

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	turbos "github.com/IOITI/wata/internal/turbo"
)

const (
	// mostRows is how many instruments a search asks for, and fewerRows how many once Saxo refuses so many: how many it gives at
	// most is written nowhere, and its own sample asks for that.
	mostRows, fewerRows = 1000, 200
	// mostPages is how many pages of a search are asked for at most.
	mostPages = 10
)

// underlyingTypes are Saxo's names for what a turbo follows.
var underlyingTypes = []string{"StockIndex", "CfdOnIndex", "Stock", "CfdOnStock"}

// listing is what a search of turbos gave, all its pages together.
type listing struct {
	rows    []*pyjson.Object
	pages   int    // in how many they came
	refused string // why Saxo gave no more
	more    bool   // there may be others
}

// many is how many turbos a search gave: at least so many, when there may be others.
func (l *listing) many() string {
	if l.more {
		return fmt.Sprintf("at least %d", len(l.rows))
	}
	return strconv.Itoa(len(l.rows))
}

// turbos says it with their name.
func (l *listing) turbos() string {
	if len(l.rows) == 1 {
		return l.many() + " turbo"
	}
	return l.many() + " turbos"
}

// turbos are those that a search finds on the turbos' exchange, a page after the other. Only an empty page says that there is no
// other: a short one may be all that Saxo gives at a time. What was found before a failure is given with it.
func (h *historian) turbos(ctx context.Context, sought *pyjson.Object) (*listing, error) {
	sought.Set("ExchangeId", h.exchange).Set("AssetTypes", strings.Join(turboTypes, ","))
	all, skip := &listing{more: true}, 0
	for all.pages < mostPages {
		rows, refused, err := h.instruments(ctx, sought.Set("$skip", skip))
		switch {
		case err != nil && all.pages == 0:
			return nil, err
		case err != nil:
			return all, err
		case refused != "" || len(rows) == 0:
			all.refused, all.more = refused, refused != ""
			return all, nil
		}
		before := len(all.rows)
		all.pages++
		all.rows = eachInstrument(all.rows, rows)
		if len(all.rows) == before {
			break // the same page again
		}
		skip += len(rows)
	}
	return all, nil
}

// instruments are a page of those that a search finds. When Saxo refuses to give mostRows, it is asked for fewer: so are the
// searches that follow, if it takes that one.
func (h *historian) instruments(ctx context.Context, sought *pyjson.Object) (rows []*pyjson.Object, refused string, err error) {
	most := cmp.Or(h.rows, mostRows)
	answer, refused, err := h.ask(ctx, h.saxo.Instruments, sought.Set("$top", most))
	if err != nil {
		return nil, "", err
	}
	if most > fewerRows && strings.HasPrefix(refused, "400 ") {
		fewer, again, err := h.ask(ctx, h.saxo.Instruments, sought.Set("$top", fewerRows))
		if err != nil {
			return nil, "", err
		}
		if again == "" {
			answer, refused, h.rows = fewer, "", fewerRows
		}
	}
	rows = answer.Objects("Data")
	return rows[:min(len(rows), most)], refused, nil
}

// everyTurbo looks for all the turbos there are: without a word, or by the directions, which their names hold, when Saxo wants
// one.
func (h *historian) everyTurbo(ctx context.Context, told *findings) (err error) {
	told.every, err = h.turbos(ctx, pyjson.Obj("IncludeNonTradable", false))
	if err != nil || told.every.refused == "" || told.every.pages > 0 {
		return err
	}
	told.wordless, told.every = told.every.refused, &listing{more: true}
	more := false
	for _, direction := range turbos.Directions {
		found, err := h.turbos(ctx, pyjson.Obj("IncludeNonTradable", false, "Keywords", string(direction)))
		if found != nil {
			told.every.rows, told.every.pages = eachInstrument(told.every.rows, found.rows), told.every.pages+found.pages
			told.every.refused, more = found.refused, more || found.more
		}
		if err != nil || found.refused != "" {
			return err
		}
	}
	told.every.more = more
	return nil
}

// group are the turbos of one underlying, which their names begin with.
type group struct {
	underlying                 string
	long, short                int
	lowest, highest            float64 // of their levels
	types, currencies, issuers []string

	nearest *pyjson.Object // the long with the highest level: the nearest to the money, whatever the price is
	level   float64
}

// groupsIn puts turbos together by their underlying, the most numerous first. unread is how many have another form of name.
func groupsIn(rows []*pyjson.Object) (groups []*group, unread int) {
	byName := map[string]*group{}
	for _, row := range rows {
		name, is := message.ReadTurboName(row.Text("Description"))
		level, err := strconv.ParseFloat(name.Level, 64)
		direction := turbos.Direction(strings.ToLower(name.Direction))
		if !is || err != nil || !direction.Known() {
			unread++
			continue
		}
		g := byName[name.Index]
		if g == nil {
			g = &group{underlying: name.Index, lowest: level, highest: level}
			byName[name.Index], groups = g, append(groups, g)
		}
		g.lowest, g.highest = min(g.lowest, level), max(g.highest, level)
		g.types, g.currencies, g.issuers = append(g.types, row.Text("AssetType")), append(g.currencies, row.Text("CurrencyCode")), append(g.issuers, name.Issuer)
		if direction == turbos.Short {
			g.short++
			continue
		}
		g.long++
		if g.nearest == nil || level > g.level {
			g.nearest, g.level = row, level
		}
	}
	for _, g := range groups {
		g.types, g.currencies, g.issuers = eachOnce(g.types), eachOnce(g.currencies), eachOnce(g.issuers)
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return cmp.Compare(b.long+b.short, a.long+a.short) })
	return groups, unread
}

// other is an underlying looked for by its name.
type other struct {
	name        string
	turbos      *listing // found by that name; nil until they are looked for
	refused     string   // why what has that name could not be looked for
	underlyings []*underlying
	chart       *chart // of the nearest to the money of its turbos
}

// groups are all the turbos found, by that name and by what they may follow.
func (o *other) groups() []*group {
	rows := o.turbos.rows
	for _, one := range o.underlyings {
		if one.turbos != nil {
			rows = eachInstrument(rows, one.turbos.rows)
		}
	}
	groups, _ := groupsIn(rows)
	return groups
}

// eachInstrument are the instruments of two searches, each once.
func eachInstrument(rows, more []*pyjson.Object) []*pyjson.Object {
	all, seen := []*pyjson.Object(nil), map[int64]bool{}
	for _, row := range slices.Concat(rows, more) {
		if uic, is := pyjson.Whole(row.Get("Identifier")); is && !seen[uic] {
			seen[uic] = true
			all = append(all, row)
		}
	}
	return all
}

// underlying is an instrument that turbos may follow.
type underlying struct {
	row    *pyjson.Object
	turbos *listing       // those that follow it, by its number; nil until they are looked for
	quote  *pyjson.Object // its price, nil when Saxo gives none
}

// priced says whether this account is given a price for it. The last one stands while the market is closed.
func (u *underlying) priced() bool {
	said := u.quote.In("Quote")
	return priceIn(said.Get("Bid")).is || priceIn(said.Get("Mid")).is
}

// search asks what a search gives: the turbos of WATA's index, what is said of one, all the turbos there are, and those of other
// underlyings.
func (h *historian) search(ctx context.Context, others []string, told *findings) (err error) {
	for i, everything := range []bool{false, true} {
		for j, direction := range turbos.Directions {
			if told.own[i][j], err = h.turbos(ctx, pyjson.Obj("Keywords", string(direction), "IncludeNonTradable", everything, "UnderlyingUics", h.underlying)); err != nil {
				return err
			}
		}
	}
	if told.quoted, err = h.quoted(ctx, told.turbos[0]); err != nil {
		return err
	}
	if err := h.everyTurbo(ctx, told); err != nil {
		return err
	}
	for _, name := range others {
		one := &other{name: name}
		told.others = append(told.others, one)
		if err := h.other(ctx, one); err != nil {
			return err
		}
	}
	return nil
}

// quoted is all that Saxo says of a turbo with its quote.
func (h *historian) quoted(ctx context.Context, one *subject) (*pyjson.Object, error) {
	return h.quote(ctx, one.UIC, one.AssetType, "DisplayAndFormat,InstrumentPriceDetails,PriceInfo,PriceInfoDetails,Quote")
}

// quote is the row of prices of an instrument, nil when Saxo gives none.
func (h *historian) quote(ctx context.Context, uic any, assetType, fields string) (*pyjson.Object, error) {
	answer, _, err := h.ask(ctx, h.saxo.InfoPrices, pyjson.Obj("Uics", pytext.Str(uic), "AssetType", assetType, "FieldGroups", fields))
	if rows := answer.Objects("Data"); err == nil && len(rows) > 0 {
		return rows[0], nil
	}
	return nil, err
}

// other looks for an underlying by its name: for its turbos, for what they may follow, and for the past prices of one.
func (h *historian) other(ctx context.Context, one *other) (err error) {
	if one.turbos, err = h.turbos(ctx, pyjson.Obj("Keywords", one.name, "IncludeNonTradable", false)); err != nil {
		return err
	}
	named, refused, err := h.instruments(ctx, pyjson.Obj("Keywords", one.name, "AssetTypes", strings.Join(underlyingTypes, ","), "IncludeNonTradable", true))
	if err != nil {
		return err
	}
	one.refused = refused
	for _, row := range firstOfType(named) {
		u := &underlying{row: row}
		one.underlyings = append(one.underlyings, u)
		if u.turbos, err = h.turbos(ctx, pyjson.Obj("IncludeNonTradable", false, "UnderlyingUics", pytext.Str(row.Get("Identifier")))); err != nil {
			return err
		}
		if u.quote, err = h.quote(ctx, row.Get("Identifier"), row.Text("AssetType"), "Quote"); err != nil {
			return err
		}
	}
	groups := one.groups()
	if len(groups) == 0 || groups[0].nearest == nil {
		return nil
	}
	near := groups[0].nearest
	uic, _ := pyjson.Whole(near.Get("Identifier"))
	one.chart, err = h.minutes(ctx, uic, near.Text("AssetType"), "UpTo", h.now, mostSamples, bidAndAsk)
	return err
}

// firstOfType are the instruments of a search that are looked at: of each type the one on its own market, or else the first.
func firstOfType(rows []*pyjson.Object) []*pyjson.Object {
	var chosen []*pyjson.Object
	for _, assetType := range underlyingTypes {
		mine := slices.DeleteFunc(slices.Clone(rows), func(row *pyjson.Object) bool {
			_, is := pyjson.Whole(row.Get("Identifier"))
			return !is || row.Text("AssetType") != assetType
		})
		if len(mine) > 0 {
			home := slices.IndexFunc(mine, func(row *pyjson.Object) bool { return pyjson.Equal(row.Get("PrimaryListing"), row.Get("Identifier")) })
			chosen = append(chosen, mine[max(home, 0)])
		}
	}
	return chosen
}

// speaking are the names of fields that may say what a turbo is.
var speaking = regexp.MustCompile(`(?i)issuer|currency|ratio|factor|direction|barrier|knock|strike|financ|underlying|multipl|expir|putcall|leverage|related|description|symbol`)

// field is something that an answer says of an instrument.
type field struct {
	name  string // with the names of what holds it: Exchange.ExchangeId
	value any
}

// fieldsIn are those of a row, those within others included.
func fieldsIn(row *pyjson.Object, under string, deep int) []field {
	var all []field
	for name, value := range row.All() {
		within, _ := value.(*pyjson.Object)
		if list, is := value.([]any); is && len(list) > 0 {
			within, _ = list[0].(*pyjson.Object) // the others are of the same form
		}
		if within != nil && deep > 0 {
			all = append(all, fieldsIn(within, under+name+".", deep-1)...)
		} else {
			all = append(all, field{under + name, value})
		}
	}
	return all
}

// speaks says whether a field tells what a turbo is: by its name, or because it holds the turbo's level or the number of what it
// follows.
func (f field) speaks(level float64, underlying string) bool {
	if number, is := pyjson.Number(f.value); is && (number == level || pytext.Str(f.value) == underlying) {
		return true
	}
	return speaking.MatchString(f.name)
}
