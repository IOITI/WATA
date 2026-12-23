package rules

import (
	"math"

	"github.com/IOITI/wata/internal/pynum"
)

// Confidence is what a signal's confidence, from 0 to 1, changes: the least an entry is taken at, and the size of its
// order (trade.config.position_sizing.confidence_scaling).
type Confidence struct {
	On      bool
	Least   float64
	Default float64 // of a signal that says none
	Bands   []Band
}

// Band is a range of confidence, its top left out, and the share of an order it is given, in percent.
type Band struct {
	From, Below pynum.Number
	Percent     pynum.Number
	Label       string
}

// Period is a stretch of the day, in minutes from midnight, its end left out, and the share of an order it is given, in
// percent.
type Period struct {
	Start, End pynum.Number
	Percent    pynum.Number
	Label      string
}

// Size is how large an order is (trade.config.buying_power and position_sizing).
type Size struct {
	FundsPercent   pynum.Number // the share of the account used
	ReservePercent pynum.Number // the cash kept aside of it
	SafetyUnits    pynum.Number // the turbos left out of each order
	ByHour         bool
	Periods        []Period // the first one a moment is in counts
	Confidence     Confidence
}

// Scale is the share of the funds an entry is given, by the minute of the trading zone's day and the signal's
// confidence.
func (s *Size) Scale(minute int, confidence *float64) float64 {
	hour, sure := s.Shares(minute, confidence)
	return hour * sure
}

// Shares are the two that Scale is made of: what the hour gives, and what the confidence does.
func (s *Size) Shares(minute int, confidence *float64) (hour, sure float64) {
	return s.hourPercent(minute) / 100, s.confidencePercent(confidence) / 100
}

func (s *Size) hourPercent(minute int) float64 {
	if s.ByHour {
		for _, period := range s.Periods {
			if period.Start.Float() <= float64(minute) && float64(minute) < period.End.Float() {
				return period.Percent.Float()
			}
		}
	}
	return 100
}

func (s *Size) confidencePercent(confidence *float64) float64 {
	if s.Confidence.On {
		given := s.Confidence.Default
		if confidence != nil {
			given = *confidence
		}
		for _, band := range s.Confidence.Bands {
			if band.From.Float() <= given && given < band.Below.Float() {
				return band.Percent.Float()
			}
		}
	}
	return 100
}

// Funds are what an order may cost, of the account's spending power.
func (s *Size) Funds(power, scale float64) float64 {
	return power * (max(0, s.FundsPercent.Float()-s.ReservePercent.Float()) / 100) * scale
}

// Units is how many turbos an order buys at an ask; 0 when the funds are short.
func (s *Size) Units(power, ask, scale float64) int {
	funds, safety := s.Funds(power, scale), s.SafetyUnits.Float()
	if funds < ask*(1+safety) {
		return 0
	}
	return max(0, int(math.Floor(funds/ask-safety)))
}
