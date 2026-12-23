package trades

import "math"

// band is what a value is said to be, under a limit.
type band struct {
	under float64
	label string
}

func labels(bands []band, more ...string) []string {
	all := make([]string, 0, len(bands)+len(more))
	for _, one := range bands {
		all = append(all, one.label)
	}
	return append(all, more...)
}

func bandOf(bands []band, value float64) string {
	for _, one := range bands {
		if value < one.under {
			return one.label
		}
	}
	return bands[len(bands)-1].label
}

var (
	confidences = []band{{0.5, "Under 0.5"}, {1, "0.5 to 1"}, {1.5, "1 to 1.5"}, {math.Inf(1), "1.5 and above"}}
	prices      = []band{{5, "Under 5"}, {7, "5 to 7"}, {10, "7 to 10"}, {15, "10 to 15"}, {math.Inf(1), "15 and above"}}
)

const noConfidence = "Not given"

// Confidences are what Confidence answers, in order.
func Confidences() []string { return labels(confidences, noConfidence) }

// Confidence says how sure of itself the signal of a trade was.
func Confidence(given *float64) string {
	if given == nil {
		return noConfidence
	}
	return bandOf(confidences, *given)
}

// Prices are what Price answers, in order.
func Prices() []string { return labels(prices) }

// Price says how dear the turbo of a trade was as it was bought; false when that is not known.
func Price(paid *float64) (label string, known bool) {
	if paid == nil {
		return "", false
	}
	return bandOf(prices, *paid), true
}
