package prices

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// mostShown is how many underlyings are named of those of a search.
const mostShown = 12

// findings is what came of a run of History, as far as it went.
type findings struct {
	index, underlying string // the index WATA trades, by its name and by Saxo's number
	took              time.Duration
	questions         int
	writtenTo         string // the file of every answer

	all        []*followed // every turbo of the index that WATA recorded
	fatesKnown bool

	turbos         []*subject // those whose past prices were asked for
	sets           []fieldSet // what the other field sets give of the first
	details        []*pyjson.Object
	detailsRefused string

	beside []*beside
	empty  []pytime.Date // the days on which WATA recorded none at a price the trader buys at

	own    [2][2]*listing // the longs and the shorts of the index that can be traded, then with those that cannot
	quoted *pyjson.Object // what comes with the quote of the first of turbos

	every    *listing // the turbos of every underlying; nil until they are looked for
	wordless string   // why Saxo refused a search without a word: they were looked for by their two directions then
	others   []*other
}

// fieldSet is a chart asked for with another set of fields.
type fieldSet struct {
	name string
	*chart
}

// priced says whether Saxo gives the past prices of any turbo, with a bid and an ask.
func (f *findings) priced() bool { return slices.ContainsFunc(f.turbos, (*subject).priced) }

// detailsOf is what Saxo says of how a turbo is traded, nil when it says nothing.
func (f *findings) detailsOf(one *subject) *pyjson.Object {
	return rowOf(f.details, "Uic", one)
}

// rowOf is the row of a turbo among others, its number under a name: a number may be that of an instrument of another type too.
func rowOf(rows []*pyjson.Object, number string, one *subject) *pyjson.Object {
	at := slices.IndexFunc(rows, func(row *pyjson.Object) bool {
		uic, is := pyjson.Whole(row.Get(number))
		return is && uic == one.UIC && row.Text("AssetType") == one.AssetType
	})
	if at < 0 {
		return nil
	}
	return rows[at]
}

// report is what History writes: the answers in short, then what they rest on.
func (f *findings) report() string {
	lines := []string{fmt.Sprintf("The past prices that Saxo still gives of the turbos of %s: %d questions in %s. Times are those of Paris.",
		f.index, f.questions, f.took.Round(time.Second))}
	for _, part := range []struct {
		title string
		said  []string
	}{
		{"In short", f.inShort()}, {"Each turbo asked about", f.eachTurbo()}, {"Beside what WATA recorded", f.eachDay()},
		{"What Saxo says of a turbo", f.fields()}, {"The turbos of a search that names no underlying", f.everyGroup()}, {"Other underlyings", f.eachOther()},
	} {
		if len(part.said) > 0 {
			lines = append(append(lines, "", part.title), part.said...)
		}
	}
	return strings.Join(append(lines, "", "Every answer: "+f.writtenTo), "\n")
}

// inShort answers what was asked, a line for each thing.
func (f *findings) inShort() []string {
	var said []string
	add := func(form string, values ...any) { said = append(said, fmt.Sprintf("    "+form, values...)) }
	f.pastInShort(add)
	f.besideInShort(add)
	f.searchInShort(add)
	return said
}

// pastInShort says which past prices there are, and how far back they go.
func (f *findings) pastInShort(add func(form string, values ...any)) {
	var types, late, whys []string
	single := false
	for _, one := range f.turbos {
		if one.newest == nil {
			continue
		}
		whys = append(whys, one.why)
		single = single || one.newest.single > 0
		if one.priced() {
			types, late = append(types, one.AssetType), append(late, one.newest.late())
		}
	}
	switch {
	case len(types) > 0:
		add("Past prices: a bid and an ask each minute, %s (%s).", strings.Join(eachOnce(late), " or "), strings.Join(eachOnce(types), ", "))
	case single:
		add("Past prices: one price each minute, without a bid and an ask.")
	case len(whys) > 0:
		add("Past prices: none%s.", after(", refused with ", f.turbos[0].newest.refused))
	}
	for _, why := range slices.Compact(whys) {
		asked, begins := 0, []time.Time{}
		for _, one := range f.turbos {
			if one.why != why || one.newest == nil {
				continue
			}
			asked++
			if one.priced() {
				begins = append(begins, one.from())
			}
		}
		back := ""
		if len(begins) > 0 {
			longest, shortest := dayOf(slices.MinFunc(begins, time.Time.Compare)), dayOf(slices.MaxFunc(begins, time.Time.Compare))
			if back = ", back to " + longest; shortest != longest {
				back += " for the longest and " + shortest + " for the shortest"
			}
		}
		add("Turbos %s: %d of %d have them%s.", why, len(begins), asked, back)
	}
	if len(whys) > 0 && !f.fatesKnown {
		add("Which turbos were knocked out is not known: WATA did not record their index.")
	}
}

// besideInShort sums up the comparison with what WATA recorded.
func (f *findings) besideInShort(add func(form string, values ...any)) {
	var apart, theirCost, ourCost []float64
	minutes, lacking, clocks, together := 0, 0, 0, 0
	for _, b := range f.beside {
		if b.bids == nil {
			continue
		}
		apart = append(apart, b.bids.median)
		if b.theirCost != nil && b.ourCost != nil {
			theirCost, ourCost = append(theirCost, b.theirCost.median), append(ourCost, b.ourCost.median)
		}
		minutes, lacking = minutes+b.ours-b.quiet, lacking+b.ours-b.both-b.quiet
		if b.shift != nil {
			clocks++
			if b.shift.minutes == 0 {
				together++
			}
		}
	}
	median := func(of []float64) string { return shortly(pynum.Round(pynum.Median(of), 3)) }
	switch {
	case len(apart) > 0:
		add("Beside what WATA recorded (%d turbos compared of %d): the bids are %s%% apart at the median, and %s%% for the worst.",
			len(apart), len(f.beside), median(apart), shortly(slices.Max(apart)))
		if len(ourCost) > 0 {
			add("The spread there: %s%% by Saxo's past prices, and %s%% by WATA's.", median(theirCost), median(ourCost))
		}
		add("Missing there: %d of the %d minutes in which WATA had a new quote. The two clocks agree for %d of %d.", lacking, minutes, together, clocks)
	case len(f.beside)+len(f.empty) > 0:
		add("Beside what WATA recorded: nothing could be compared.")
	}
}

// searchInShort says which turbos a search lists.
func (f *findings) searchInShort(add func(form string, values ...any)) {
	if f.own[1][1] != nil {
		refused := ""
		still := map[int64]bool{}
		for _, by := range f.own {
			for _, found := range by {
				refused = cmp.Or(refused, found.refused)
				for _, row := range found.rows {
					uic, _ := pyjson.Whole(row.Get("Identifier"))
					still[uic] = true
				}
			}
		}
		var ended []string
		for _, became := range []fate{knockedOut, noLonger} {
			all, n := withFate(f.all, became), 0
			for _, one := range all {
				if still[one.UIC] {
					n++
				}
			}
			if len(all) > 0 {
				ended = append(ended, fmt.Sprintf("%d of the %d %s", n, len(all), became))
			}
		}
		can, whole := f.own[0], f.own[1]
		add("A search of the turbos of %s lists %s long and %s short, and %s and %s with those that cannot be traded%s.",
			f.index, can[0].many(), can[1].many(), whole[0].many(), whole[1].many(), after(": ", strings.Join(ended, ", ")))
		if refused != "" {
			add("One of these searches was refused: %s", refused)
		}
	}
	if all := f.every; all != nil {
		what := "A search that names no underlying"
		if f.wordless != "" {
			add("A search without a word is refused: %s", f.wordless)
			what = `A search for "long", then for "short",`
		}
		groups, _ := groupsIn(all.rows)
		switch of := several(len(groups), "underlying"); {
		case all.refused != "":
			add("%s was refused after %s: %s", what, several(len(all.rows), "turbo"), all.refused)
		case !all.more:
			add("%s lists every turbo: %d, of %s.", what, len(all.rows), of)
		case all.pages > 0:
			add("%s lists %s of %s, and there may be others.", what, several(len(all.rows), "turbo"), of)
		}
	}
	for _, one := range f.others {
		if one.turbos == nil {
			continue
		}
		groups := one.groups()
		if len(groups) == 0 {
			add("%s: no turbo found.", one.name)
			continue
		}
		past := "not asked for"
		if one.chart != nil {
			past = "none"
			if one.chart.both > 0 {
				past = "a bid and an ask each minute"
			}
		}
		add("%s: %d long and %d short turbos of %s; past prices: %s.", one.name, groups[0].long, groups[0].short, groups[0].underlying, past)
	}
}

// eachTurbo says what came of each, the field sets after the first.
func (f *findings) eachTurbo() []string {
	var said []string
	for i, one := range f.turbos {
		if one.newest == nil {
			continue
		}
		title := fmt.Sprintf("    %s: %s (UIC %d, %s), recorded from %s to %s", one.why, one.name(), one.UIC, one.AssetType, one.first, one.last)
		if one.fate == knockedOut {
			title += ", out on " + one.out.String()
		}
		line := "        " + one.newest.said()
		if first := one.from(); !first.IsZero() {
			line += ", from " + stamp(first)
			if since := one.newest.since; !since.IsZero() && !since.Equal(first) {
				line += " (Saxo says " + stamp(since) + ")"
			}
			line += " to " + stamp(one.newest.end())
		}
		if one.newest.version != nil {
			line += ", version " + pytext.Str(one.newest.version)
		}
		if f.details != nil && !one.described {
			line += "; Saxo no longer says how it is traded"
		}
		said = append(said, title, line)
		if i == 0 {
			for _, set := range append([]fieldSet{{bidAndAsk, one.newest}}, f.sets...) {
				said = append(said, fmt.Sprintf("        fields %s: %s", set.name, cmp.Or(strings.Join(set.fields, ", "), set.said())))
			}
		}
	}
	if f.detailsRefused != "" {
		said = append(said, "    How they are traded was refused: "+f.detailsRefused)
	}
	return said
}

// from is when the past prices of a turbo begin: no time when it has none.
func (s *subject) from() time.Time {
	first := s.newest.begin()
	if s.oldest != nil && s.oldest.rows.Len() > 0 && (first.IsZero() || s.oldest.begin().Before(first)) {
		first = s.oldest.begin()
	}
	return first
}

// said is what a chart holds.
func (c *chart) said() string {
	n := c.rows.Len()
	prices := "without a price"
	switch {
	case c.refused != "":
		return "refused: " + c.refused
	case n == 0:
		return "no minute"
	case c.both == n:
		prices = "a bid and an ask"
	case c.both > 0:
		prices = fmt.Sprintf("a bid and an ask in %d of %d minutes", c.both, n)
	case c.single > 0:
		prices = "one price alone"
	}
	if c.under > 0 {
		prices += fmt.Sprintf(" (the ask under the bid in %d)", c.under)
	}
	return prices + ", " + c.late()
}

func (c *chart) late() string {
	if minutes, is := pyjson.Number(c.delayed); is && minutes != 0 {
		return shortly(minutes) + " min late"
	}
	return "not late"
}

func stamp(at time.Time) string { return at.In(paris).Format("2006-01-02 15:04") }
func dayOf(at time.Time) string { return at.In(paris).Format(time.DateOnly) }

// eachDay compares each turbo of each day.
func (f *findings) eachDay() []string {
	var said []string
	for _, one := range f.empty {
		said = append(said, fmt.Sprintf("    %s: of the turbos whose past prices Saxo gives, WATA recorded none at a price the trader buys at.", one))
	}
	for _, b := range f.beside {
		title := fmt.Sprintf("    %s  %s: ", b.day, b.name())
		if b.refused != "" {
			said = append(said, title+"refused: "+b.refused)
			continue
		}
		said = append(said, fmt.Sprintf("%s%d minutes from Saxo and %d from WATA, %d in common; WATA alone had a new quote in %d, and an old one in %d",
			title, b.theirs, b.ours, b.both, b.ours-b.both-b.quiet, b.quiet))
		if b.bids == nil {
			continue
		}
		said = append(said,
			fmt.Sprintf("        apart, at the median, at p90 and at most: the bid at a minute's end %s (%s cents), its highest %s, its lowest %s, the ask at a minute's start %s",
				percents(b.bids), shortly(b.cents.median), percents(b.highs), percents(b.lows), percents(b.asks)),
			fmt.Sprintf("        from the bid to the ask: %s for Saxo, %s for WATA", percents(b.theirCost), percents(b.ourCost)))
		if s := b.shift; s != nil {
			line := fmt.Sprintf("        clocks: the nearest at the same minute, %s%% apart on average", shortly(pynum.Round(s.atOnce, 3)))
			if s.minutes != 0 {
				line = fmt.Sprintf("        clocks: the nearest when Saxo's minutes are read %d min later, %s%% apart on average and not %s%%",
					s.minutes, shortly(pynum.Round(s.then, 3)), shortly(pynum.Round(s.atOnce, 3)))
			}
			said = append(said, line)
		}
	}
	return said
}

func percents(s *spread) string {
	if s == nil {
		return "unknown"
	}
	return fmt.Sprintf("%s%%, %s%%, %s%%", shortly(s.median), shortly(s.p90), shortly(s.most))
}

// fields are what a search, the details and the quote of the first turbo say of it, and where its level and what it follows are.
func (f *findings) fields() []string {
	if f.own[1][1] == nil {
		return nil
	}
	one := f.turbos[0]
	var found []*pyjson.Object
	for _, by := range f.own {
		for _, listing := range by {
			found = append(found, listing.rows...)
		}
	}
	var said []string
	for _, from := range []struct {
		name string
		row  *pyjson.Object
	}{{"a search", rowOf(found, "Identifier", one)}, {"its details", f.detailsOf(one)}, {"its quote", f.quoted}} {
		if from.row == nil {
			said = append(said, "    In "+from.name+": nothing")
			continue
		}
		var speaking, silent []string
		for _, field := range fieldsIn(from.row, "", 2) {
			if field.speaks(one.Level, f.underlying) {
				speaking = append(speaking, field.name+" = "+pytext.Head(pytext.Str(field.value), 80))
			} else {
				silent = append(silent, field.name)
			}
		}
		said = append(said, "    In "+from.name+": "+cmp.Or(strings.Join(speaking, "; "), "nothing that says what it is"), "        and "+strings.Join(silent, ", "))
	}
	return said
}

// everyGroup names the underlyings that have the most turbos.
func (f *findings) everyGroup() []string {
	if f.every == nil || len(f.every.rows) == 0 {
		return nil
	}
	groups, unread := groupsIn(f.every.rows)
	said := []string{fmt.Sprintf("    %s in %s, %d with a name of another form", several(len(f.every.rows), "turbo"), several(f.every.pages, "page"), unread)}
	return append(said, groupLines(groups)...)
}

func groupLines(groups []*group) []string {
	var said []string
	for _, g := range groups[:min(len(groups), mostShown)] {
		said = append(said, fmt.Sprintf("    %s: %d long and %d short, levels from %s to %s, in %s, by %s, %s", g.underlying, g.long, g.short,
			shortLevel(g.lowest), shortLevel(g.highest), strings.Join(g.currencies, " and "), strings.Join(g.issuers, " and "), strings.Join(g.types, " and ")))
	}
	if more := len(groups) - mostShown; more > 0 {
		said = append(said, "    and "+several(more, "other underlying"))
	}
	return said
}

// several is how many there are of something, in the singular when there is one.
func several(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// shortLevel is a level as it is written, in decimals.
func shortLevel(level float64) string { return pynum.Repr(math.Round(level*1e4) / 1e4) }

// eachOther says what was found of the other underlyings.
func (f *findings) eachOther() []string {
	var said []string
	for _, one := range f.others {
		if one.turbos == nil {
			continue
		}
		said = append(said, fmt.Sprintf("    %s: %s found by this name%s", one.name, one.turbos.turbos(), after(": refused, ", one.turbos.refused)))
		groups := one.groups()
		for _, line := range groupLines(groups) {
			said = append(said, "    "+line)
		}
		for _, u := range one.underlyings {
			line := fmt.Sprintf("        %s %s, %s (%s, in %s)", u.row.Text("AssetType"), pytext.Str(u.row.Get("Identifier")),
				orNothing(u.row.Get("Description")), orNothing(u.row.Get("ExchangeId")), orNothing(u.row.Get("CurrencyCode")))
			if u.turbos != nil {
				line += fmt.Sprintf(": %s by this number%s", u.turbos.turbos(), after(": refused, ", u.turbos.refused))
			}
			quote := u.quote.In("Quote")
			if given := "no price for this account"; u.quote != nil {
				if u.priced() {
					given = "a price for this account"
				}
				line += fmt.Sprintf("; %s (%s, market %s)", given, orNothing(quote.Get("PriceTypeBid")), orNothing(quote.Get("MarketState")))
			}
			said = append(said, line)
		}
		if one.refused != "" {
			said = append(said, "        what has this name: refused, "+one.refused)
		}
		if one.chart != nil {
			line := fmt.Sprintf("        past prices of %s: %s", orNothing(groups[0].nearest.Get("Description")), one.chart.said())
			if one.chart.rows.Len() > 0 {
				line += ", up to " + stamp(one.chart.end())
			}
			if !one.chart.since.IsZero() {
				line += ", and Saxo says from " + stamp(one.chart.since)
			}
			said = append(said, line)
		}
	}
	return said
}

// after is a text behind what leads to it, nothing when there is none.
func after(lead, text string) string {
	if text == "" {
		return ""
	}
	return lead + text
}
