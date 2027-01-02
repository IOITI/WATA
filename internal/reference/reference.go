// Package reference reads the answers kept for the tests that hold a package to them. Only tests import it.
//
// WATA's Python, or Python itself, was asked many questions, and each was written with its answer, one JSON object a line, in
// the testdata/python folder of the Go package that was to answer the same. The Go goes on alone since December 2026, and no
// question is asked of the Python any more: these answers are what the Go did when it took its place, and hold it to that
// until a change means otherwise. Those that a change contradicts on purpose are taken out of their file by the test itself,
//
//	WATA_FORGET=1 go test ./internal/rules
//
// and what the Go answers from then on is held by a test of its own.
package reference

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Float is a float64 as Python's float.hex() writes it: every bit of it.
type Float float64

// UnmarshalJSON reads "0x1.8p+1", "inf" or "nan".
func (f *Float) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	x, err := strconv.ParseFloat(text, 64)
	*f = Float(x)
	return err
}

// Is says whether x is that number: the same bits, any NaN being NaN.
func (f Float) Is(x float64) bool {
	return math.Float64bits(float64(f)) == math.Float64bits(x) || f != f && x != x
}

// Floats are several of them.
type Floats []Float

// Values are the same as Go numbers.
func (f Floats) Values() []float64 {
	values := make([]float64, len(f))
	for i, x := range f {
		values[i] = float64(x)
	}
	return values
}

// Renamed is what the Python said and the Go says otherwise: a command's name.
type Renamed struct{ Was, Is string }

// told is how many of the answers that differ are written out; the others are counted.
const told = 8

// Each reads testdata/python/<name>.jsonl and hands each question and its answer to check, which says how Go's answer
// differs from it, or nil. What the Python's own tests asked of it (<name>.recorded.jsonl) is asked too, where there is some.
//
// The answers are read with the words that the Go says since it goes on alone.
func Each[C any](t *testing.T, name string, check func(c C) error, renamed ...Renamed) {
	t.Helper()
	path := filepath.Join("testdata", "python", name+".jsonl")
	asked, found := each(t, path, name, check, renamed)
	if !found {
		t.Fatalf("the answers kept are missing: %s", path)
	}
	if asked == 0 {
		t.Fatalf("%s holds no answer: this test goes with the last of them", path)
	}
	each(t, strings.TrimSuffix(path, ".jsonl")+".recorded.jsonl", name+", recorded", check, renamed)
}

// each asks what one file holds: how many questions, and whether the file is there.
func each[C any](t *testing.T, path, name string, check func(c C) error, renamed []Renamed) (asked int, found bool) {
	t.Helper()
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false
	}
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	wrong, kept := 0, []byte(nil)
	forget := os.Getenv("WATA_FORGET") != ""
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<26)
	for lines.Scan() {
		line := lines.Text()
		for _, words := range renamed {
			line = strings.ReplaceAll(line, words.Was, words.Is)
		}
		var c C
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&c); err != nil {
			t.Fatalf("%s, line %d: %v", path, asked+1, err)
		}
		asked++
		err := check(c)
		switch {
		case err == nil:
			kept = append(append(kept, lines.Bytes()...), '\n')
		case forget:
			wrong++
		default:
			if wrong++; wrong <= told {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	switch {
	case wrong == 0:
	case forget:
		if err := os.WriteFile(path, kept, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d answers of %d are forgotten", name, wrong, asked)
	default:
		t.Errorf("%s: %d answers of %d differ from Python's (when the Go is to answer otherwise from now on: WATA_FORGET=1)", name, wrong, asked)
	}
	return asked, true
}

// Root is the repository's.
func Root(t *testing.T) string {
	t.Helper()
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for root := here; ; root = filepath.Dir(root) {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return root
		}
		if root == filepath.Dir(root) {
			t.Fatal("no go.mod above " + here)
		}
	}
}

// File is a file of the repository, by its path from the root.
func File(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(Root(t), filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// counts are those the Python wrote as "3 trade(s)", or as it does for many ("1 of its days were"), told from the others by the
// words around them.
var counts = []struct {
	now *regexp.Regexp
	was string
}{
	{regexp.MustCompile(`has (\d+) trades? over (\d+) tested days?:`), "has $1 trade(s) over $2 tested day(s):"},
	{regexp.MustCompile(`(\d+|None) ((?:real |paper )?trade|weekday|day|other rule)s?( judged of the | since the test | since its reference |` +
		`, [+-]| in shadow of | to fetch when | lost more than | of history before | not sent: | to draw from: )`), "$1 $2(s)$3"},
	{regexp.MustCompile(`stopped (\d+) process(?:es)? during`), "stopped $1 process(es) during"},
	{regexp.MustCompile(`\b1 of its days was recorded for less than its whole hours`), "1 of its days were recorded for less than their whole hours"},
}

// Uncounted gives a text of the Go back in the words of the Python's answers: the console says "3 trades" and "1 trade" since
// v1.11.0, where the Python said "3 trade(s)". What is kept of an answer may be a digest, which has no words to replace.
func Uncounted(text string) string {
	for _, count := range counts {
		text = count.now.ReplaceAllString(text, count.was)
	}
	return text
}

// percentage and amount are theirs as the console writes them since v1.11.0, the sign of the euro written out or as JSON may.
var (
	percentage = regexp.MustCompile(`(\d|None)%`)
	amount     = regexp.MustCompile(`(€|\\u20ac)(\d(?:[\d,.]*\d)?|None)`)
)

// Spaced gives the percentages and the amounts of a text of the Go back as the Python's answers write them, "95 %" and "5.00 €": the
// server's sentences say "95%" and "€5.00" since v1.11.0, as the pages do. Only for answers where the Python wrote none without
// its space.
func Spaced(text string) string {
	return amount.ReplaceAllString(percentage.ReplaceAllString(text, "$1 %"), "$2 $1")
}

// Different says that an answer is not Python's: what was asked, Go's answer, Python's.
func Different(asked string, got, want any) error {
	return fmt.Errorf("%s: Go says %v, Python %v", asked, got, want)
}
