// Package modelled makes turbos up from an index, for the days the price recorder kept none: each day a ladder of
// knock-out levels around the index's first price, each turbo priced as the recorded ones were at the same distance from
// their level, and knocked out when the index crosses it. Months and years of an index are downloaded, a few weeks of
// turbos were recorded: a strategy is tried on the first with what was measured on the second.
//
// Until it is checked on the recorded days, a run on made-up turbos is a guess, and says so.
package modelled

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// format is that of the measure's file: one of another cannot be used.
	format = 1
	// Under this many recorded days, a measure is said to be thin.
	fewDays = 5
	// What a measure that does not say them is taken to have.
	usualZone     = "Europe/Paris"
	usualDecimals = 2
	usualSpread   = 0.01
)

// Calibration is what turbos are made up by: the recorded ones, measured against an index.
type Calibration struct {
	MadeAt     string
	Indice     string // whose turbos they were
	Underlying Underlying
	Zone       string   // the hours and the minutes are its own
	Days       []string // measured
	Rules      []Rule   // one for each direction
	Spreads    []Spread // of the hours turbos were quoted in
	// The minutes of the day they were quoted from and until.
	FirstMinute, LastMinute int
	Decimals                int     // of their prices
	Issuer                  *string // of the most of them
	FewDays                 bool
}

// Underlying is the asset the turbos are measured against, then made up from, and which of its prices.
type Underlying struct {
	Provider, Key string
	Side          bars.Side
}

// usual is that of a measure that does not name it.
var usual = Underlying{Provider: "dukascopy", Key: "us100", Side: bars.BidSide}

// Rule is how the turbos of a direction are priced.
type Rule struct {
	Direction turbo.Direction
	// Factor is how many euros a turbo gains with a point of the index: its parity, and the euro's rate against the dollar,
	// held at what it was.
	Factor float64
	// Offset is how many points its price would be nothing at from its knock-out level: the issuer's margin.
	Offset float64
	// Spacing is how many points lie between two of the levels the trader could choose from.
	Spacing      float64
	Turbos, Bars int // it was measured on
	// How well it gives the recorded bids: the share of their moves it explains, and how far it is from one in the middle,
	// in euros and in percent of it.
	R2, ErrorEUR, ErrorPercent *float64
}

// price is the bid of a turbo with a knock-out level, the index being at another.
func (r *Rule) price(index, knockOut float64) float64 {
	nothing := knockOut + r.Offset
	if r.Direction == turbo.Long {
		return float64(r.Factor * (index - nothing))
	}
	return float64(r.Factor * (nothing - index))
}

// Spread is that of the turbos in the middle, in an hour of the day.
type Spread struct {
	Hour  int
	Euros float64
}

// Read reads the measure a run was given.
func Read(path string) (*Calibration, error) {
	data, err := os.ReadFile(path)
	var file any
	if err == nil {
		file, err = pyjson.Unmarshal(data)
	}
	if err != nil {
		return nil, fmt.Errorf("No measure of the turbos at %s: measure them first", path)
	}
	return calibrationOf(file)
}

// errOther is said of a file that lacks what a turbo is made up by.
var errOther = errors.New("The turbo model's measure is missing or of another version: measure it again")

func calibrationOf(file any) (*Calibration, error) {
	said, _ := file.(*pyjson.Object)
	version, _ := pyjson.Real(said.Get("format"))
	directions, _ := said.Get("directions").(*pyjson.Object)
	quoting, known := said.Get("quoting").(*pyjson.Object)
	if version != format || directions.Len() == 0 || !known {
		return nil, errOther
	}
	c := &Calibration{
		MadeAt: text(said, "made_at"), Indice: text(said, "indice"), Underlying: usual, Zone: usualZone,
		FirstMinute: whole(quoting, "first_minute"), LastMinute: whole(quoting, "last_minute"), Decimals: usualDecimals,
	}
	if of, named := said.Get("underlying").(*pyjson.Object); named && of.Len() > 0 {
		c.Underlying = Underlying{Provider: text(of, "provider"), Key: text(of, "key"), Side: bars.BidSide}
		if text(of, "side") == string(bars.AskSide) {
			c.Underlying.Side = bars.AskSide
		}
	}
	if said.Has("timezone") {
		c.Zone = text(said, "timezone")
	}
	if said.Has("decimals") {
		c.Decimals = whole(said, "decimals")
	}
	if issuer, named := said.Get("issuer").(string); named {
		c.Issuer = &issuer
	}
	c.FewDays, _ = said.Get("few_days").(bool)
	days, _ := said.Get("days").([]any)
	for _, day := range days {
		c.Days = append(c.Days, pytext.Str(day))
	}
	for direction, measured := range directions.All() {
		of, _ := measured.(*pyjson.Object)
		factor, offset, spacing := number(of, "factor"), number(of, "offset"), number(of, "spacing")
		if factor == nil || offset == nil || spacing == nil {
			return nil, errOther
		}
		c.Rules = append(c.Rules, Rule{
			Direction: turbo.Direction(direction), Factor: *factor, Offset: *offset, Spacing: *spacing,
			Turbos: whole(of, "turbos"), Bars: whole(of, "bars"),
			R2: number(of, "r2"), ErrorEUR: number(of, "error_eur"), ErrorPercent: number(of, "error_percent"),
		})
	}
	spreads, _ := said.Get("spread_by_hour").(*pyjson.Object)
	for hour, spread := range spreads.All() {
		at, err := strconv.Atoi(hour)
		euros, is := pyjson.Number(spread)
		if err != nil || !is {
			return nil, errOther
		}
		c.Spreads = append(c.Spreads, Spread{at, euros})
	}
	return c, nil
}

func text(from *pyjson.Object, name string) string {
	read, _ := from.Get(name).(string)
	return read
}

func whole(from *pyjson.Object, name string) int {
	read, _ := pyjson.Whole(from.Get(name))
	return int(read)
}

func number(from *pyjson.Object, name string) *float64 {
	if read, is := pyjson.Number(from.Get(name)); is {
		return &read
	}
	return nil
}

// Object is the measure as its file has it.
func (c *Calibration) Object() *pyjson.Object {
	directions, spreads := &pyjson.Object{}, &pyjson.Object{}
	for _, rule := range c.Rules {
		directions.Set(string(rule.Direction), pyjson.Obj(
			"factor", rule.Factor, "offset", rule.Offset, "spacing", rule.Spacing, "turbos", rule.Turbos, "bars", rule.Bars,
			"r2", pyjson.OrNull(rule.R2), "error_eur", pyjson.OrNull(rule.ErrorEUR), "error_percent", pyjson.OrNull(rule.ErrorPercent),
		))
	}
	for _, spread := range c.Spreads {
		spreads.Set(strconv.Itoa(spread.Hour), spread.Euros)
	}
	return pyjson.Obj(
		"format", format, "made_at", c.MadeAt, "indice", c.Indice, "underlying", c.Underlying.object(), "timezone", c.Zone,
		"days", c.Days, "directions", directions, "spread_by_hour", spreads,
		"quoting", pyjson.Obj("first_minute", c.FirstMinute, "last_minute", c.LastMinute),
		"decimals", c.Decimals, "issuer", pyjson.OrNull(c.Issuer), "few_days", c.FewDays,
	)
}

func (u Underlying) object() *pyjson.Object {
	return pyjson.Obj("provider", u.Provider, "key", u.Key, "side", string(u.Side))
}

// MadeWith is what a run on turbos made up by it says of them.
func (c *Calibration) MadeWith() *pyjson.Object {
	apart := &pyjson.Object{}
	for _, rule := range c.Rules {
		apart.Set(string(rule.Direction), pyjson.OrNull(rule.ErrorPercent))
	}
	return pyjson.Obj(
		"kind", "modelled", "made_at", c.MadeAt, "underlying", c.Underlying.object(), "days", len(c.Days), "few_days", c.FewDays,
		"error_percent", apart,
	)
}

// Lines say it to whoever asked for the measure.
func (c *Calibration) Lines() []string {
	lines := make([]string, 0, len(c.Rules)+1)
	for _, rule := range c.Rules {
		lines = append(lines, fmt.Sprintf(
			"%s: %s € a point, level %s points from the knock-out, levels every %s points; %d turbos, R² %s, median error %s € (%s %%)",
			rule.Direction, pynum.Fixed(rule.Factor, 6), pynum.Signed(rule.Offset, 1), pynum.General(rule.Spacing, 6), rule.Turbos,
			pytext.Str(pyjson.OrNull(rule.R2)), pytext.Str(pyjson.OrNull(rule.ErrorEUR)), pytext.Str(pyjson.OrNull(rule.ErrorPercent)),
		))
	}
	return append(lines, fmt.Sprintf(
		"%d days; quoted %02d:%02d to %02d:%02d",
		len(c.Days), c.FirstMinute/60, c.FirstMinute%60, c.LastMinute/60, c.LastMinute%60,
	))
}
