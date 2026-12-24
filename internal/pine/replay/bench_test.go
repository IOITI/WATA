package replay

import (
	"bytes"
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// same says how an answer differs from Python's, both in JSON.
func same(asked string, got any, want string) error {
	if text := string(pyjson.MustMarshal(got, pyjson.Style{})); text != want {
		return reference.Different(asked, text, want)
	}
	return nil
}

func TestAProfileSaysWhereTheTimeWentAsPythons(t *testing.T) {
	reference.Each(t, "profiles", func(c struct{ Profile, Program, Want string }) error {
		profile, err := pyjson.UnmarshalString(c.Profile)
		if err != nil {
			return err
		}
		return same(c.Profile, timeSpent(profile.(*pyjson.Object), "runner.mjs", c.Program), c.Want)
	})
}

func TestTheSignalsOfTwoScriptsAreComparedAsPythons(t *testing.T) {
	read := func(text string) (signals []signal) {
		lists, err := pyjson.UnmarshalString(text)
		if err != nil {
			t.Fatal(err)
		}
		for _, list := range lists.([]any) {
			one := list.([]any)
			made := signal{bar: one[0].(string), action: pine.Action(one[2].(string))}
			if title, is := one[1].(string); is {
				made.title = &title
			}
			if confidence, is := one[3].(float64); is {
				made.confidence = &confidence
			}
			signals = append(signals, made)
		}
		return signals
	}
	reference.Each(t, "comparisons", func(c struct{ First, Second, Want string }) error {
		return same(c.First+c.Second, compared(read(c.First), read(c.Second)), c.Want)
	})
}

func TestTheSpreadOfCostsIsPythons(t *testing.T) {
	reference.Each(t, "spreads", func(c struct {
		Milliseconds []int64
		Seconds      reference.Floats
		Want         string
	}) error {
		if c.Milliseconds != nil {
			return same(fmt.Sprint(c.Milliseconds), spread(slices.Clone(c.Milliseconds)), c.Want)
		}
		return same(fmt.Sprint(c.Seconds), spread(c.Seconds.Values()), c.Want)
	})
}

var (
	severalSeconds = regexp.MustCompile(`"seconds": \{[^}]*\}`)
	whatItTook     = regexp.MustCompile(`"(seconds|memory_mb|memory_at_start_mb|held_mb)": (null|[-0-9.e]+)`)
)

func TestTheBenchmarkAnswersAsPythons(t *testing.T) {
	type asked struct {
		arguments
		Day             string
		Heap            *int `json:"memory-mb"`
		Repeat, Appends *int
		Full, Profile   bool
		Against         string
	}
	or := func(given *int, usual int) int { return *cmp.Or(given, &usual) }
	reference.Each(t, "benches", func(c question[asked]) error {
		return answers(t, c, func(one *asked) (*arguments, printed) {
			return &one.arguments, Bench{
				Of: one.asked(), Day: day(t, one.Day), Heap: or(one.Heap, Heap), Repeat: or(one.Repeat, 3), Appends: or(one.Appends, 200),
				Full: one.Full, Against: one.Against, Profile: one.Profile,
			}.Print
		}, func(out string, heard []byte) (string, string) {
			out = whatItTook.ReplaceAllString(severalSeconds.ReplaceAllString(out, `"seconds": {}`), `"$1": 0`)
			// The keys of what the runner is told are in an order of their own.
			var lines []string
			for line := range bytes.Lines(heard) {
				told, err := pyjson.Unmarshal(line)
				if err != nil {
					t.Fatal(err)
				}
				lines = append(lines, string(pyjson.MustMarshal(told, pyjson.Style{SortKeys: true})))
			}
			return out, digest([]byte(strings.Join(lines, "\n")))
		})
	})
}

// V8 says when each sample was taken after the one before it, and may say that it was before.
func TestATimeBackwardsIsNone(t *testing.T) {
	profile, err := pyjson.UnmarshalString(`{"nodes": [{"id": 1, "callFrame": {"functionName": "f"}}], "samples": [1, 1], "timeDeltas": [-9000, 2000]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := timeSpent(profile.(*pyjson.Object), "runner.mjs", "").Get("milliseconds"); got != int64(2) {
		t.Errorf("%v ms of 2", got)
	}
}
