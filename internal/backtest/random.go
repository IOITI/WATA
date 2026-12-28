package backtest

import (
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// How many times the days are traded with entries at random, and what the draws are made from, unless a run says another.
const (
	Repetitions     = 100
	MostRepetitions = 500
	Seed            = 1
)

// The first number of a random entry's signal, far from those of a run's.
const firstRandom = 1_000_000

var bothSides = []string{simulated.EnterLong, simulated.EnterShort}

// minutes are the hours of the day a strategy entered in, both its first minute and its last.
type minutes struct{ first, last int }

// entryHours are the earliest and the latest minute of the day a run's entries reached the trader at. There are none
// without an entry.
func entryHours(events []simulated.Event, zone *time.Location) (hours minutes, any bool) {
	for _, event := range events {
		if !simulated.Enters(event.Action) {
			continue
		}
		minute := minuteOf(event.ArrivedAt, zone)
		if !any {
			hours, any = minutes{minute, minute}, true
		}
		hours = minutes{min(hours.first, minute), max(hours.last, minute)}
	}
	return hours, any
}

func minuteOf(moment float64, zone *time.Location) int {
	local := pytime.FromTimestamp(moment, zone)
	return local.Hour()*60 + local.Minute()
}

// moments are the ten seconds of a day in those hours that the recorder was listening at.
func (m minutes) moments(day *recorded.Day, zone *time.Location) []int64 {
	start := day.Start - day.Start%recorded.Step
	local, last := time.Unix(start, 0).In(zone), time.Unix(day.End-1, 0).In(zone)
	// The local time is counted from the day's first, and looked up only on the days the clocks change.
	_, before := local.Zone()
	_, after := last.Zone()
	begins := int64(local.Hour()*3600 + local.Minute()*60 + local.Second())
	var moments []int64
	for at := start; at < day.End; at += recorded.Step {
		minute := int((begins+at-start)/60) % (24 * 60)
		if before != after {
			minute = minuteOf(float64(at), zone)
		}
		if m.first <= minute && minute <= m.last && day.Listened(at) {
			moments = append(moments, at)
		}
	}
	return moments
}

// randomEntries are as many entries of a day as there may be, each at one of the moments and long or short, by the toss
// of a coin.
func randomEntries(day *recorded.Day, moments []int64, count int, seed int64, repetition int) []simulated.Event {
	if count <= 0 || len(moments) == 0 {
		return nil
	}
	draw := pyrand.NewString(fmt.Sprintf("%d:%d:%s", seed, repetition, day.Date))
	chosen := pyrand.Sample(draw, moments, min(count, len(moments)))
	slices.Sort(chosen)
	events := make([]simulated.Event, len(chosen))
	for i, at := range chosen {
		events[i] = simulated.Event{
			ID: firstRandom + i, Source: simulated.FromRandom, Action: pyrand.Choice(draw, bothSides),
			ArrivedAt: float64(at), AlertAt: float64(at), Indice: day.Indice,
		}
	}
	return events
}

// chance is what a run is set against, for a run is never read alone: its days traded again and again with entries at
// random, under the same rules and on the same recorded turbos.
//
// Each day of a repetition has as many entries as the strategy's own signals of entry that day, at random moments of the
// hours the strategy entered in over the whole run. Nothing closes them but what closes any position: the monitor, the
// next entry, the day's close. They are drawn from the seed, the repetition and the day, so that two runs over the same
// days are set against the same entries.
type chance struct {
	seed     int64
	hours    minutes
	zone     *time.Location
	accounts []*simulated.Account
	entries  int // drawn for each repetition
}

func newChance(s *settings.Settings, zone *time.Location, repetitions int, seed int64, hours minutes, samples simulated.Samples) (*chance, error) {
	c := &chance{seed: seed, hours: hours, zone: zone, accounts: make([]*simulated.Account, repetitions)}
	for i := range c.accounts {
		fills, err := simulated.FillsFor(s, s, samples, fmt.Sprintf("%d:random:%d", seed, i))
		if err != nil {
			return nil, err
		}
		if c.accounts[i], err = simulated.NewAccount(s, fills); err != nil {
			return nil, err
		}
		c.accounts[i].Quiet = true
	}
	return c, nil
}

// trade makes each repetition trade a day on which the strategy had so many entries.
func (c *chance) trade(day *recorded.Day, entries int, closing []simulated.Event) {
	c.entries += entries
	var moments []int64
	if entries > 0 {
		moments = c.hours.moments(day, c.zone)
	}
	for repetition, account := range c.accounts {
		account.Trade(day, append(randomEntries(day, moments, entries, c.seed, repetition), closing...))
	}
}

func (c *chance) finish() {
	for _, account := range c.accounts {
		account.Finish()
	}
}

// totals are what each repetition made of the days tested, compounded as a run's total is.
func (c *chance) totals(tested map[string]bool) []float64 {
	totals := make([]float64, len(c.accounts))
	for i, account := range c.accounts {
		var results []float64
		for _, day := range account.Days {
			if tested[day.Day] {
				results = append(results, day.Percent)
			}
		}
		totals[i] = rules.Compounded(results)
	}
	return totals
}

// means are what a trade of each repetition made on average, in percent of its stake: nil for one that made none.
func (c *chance) means() []any {
	found := make([]any, len(c.accounts))
	for i, account := range c.accounts {
		if account.Made > 0 {
			found[i] = pynum.Round(account.Results/float64(account.Made), 4)
		}
	}
	return found
}

// trades are how many each repetition made.
func (c *chance) trades() []int {
	made := make([]int, len(c.accounts))
	for i, account := range c.accounts {
		made[i] = account.Made
	}
	return made
}
