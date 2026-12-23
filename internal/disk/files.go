package disk

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// The files a folder of samples holds: every sample, one a line, and the newest with its trend.
const (
	SamplesFile = "samples.jsonl"
	LatestFile  = "latest.json"
)

// Kept is a sample read back, with the moment it was taken.
type Kept struct {
	At     time.Time
	Sample *pyjson.Object
}

// SamplesIn are the samples of a text of lines, oldest first. A line cut short by a stop is left out.
func SamplesIn(text string) []Kept {
	var found []Kept
	for line := range strings.SplitSeq(text, "\n") {
		value, err := pyjson.UnmarshalString(line)
		if err != nil {
			continue
		}
		if sample, is := value.(*pyjson.Object); is {
			if at, _, read := Moment(sample.Get("at")); read {
				found = append(found, Kept{at, sample})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b Kept) int { return a.At.Compare(b.At) })
	return found
}

// ReadSamples are the samples a file keeps, none when it cannot be read.
func ReadSamples(path string) []Kept {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return SamplesIn(strings.ReplaceAll(string(content), "\r", "\n"))
}

// ReadLatest is the newest sample with its trend, nil when there is none or it cannot be read.
func ReadLatest(path string) *pyjson.Object {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	value, err := pyjson.Unmarshal(content)
	latest, is := value.(*pyjson.Object)
	if err != nil || !is {
		return nil
	}
	return latest
}
