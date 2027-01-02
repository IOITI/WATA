package reference

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAnswersThatAChangeContradictsAreForgottenOnlyWhenAsked(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join("testdata", "python", "sums.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const answers = `{"a": 1, "sum": 2}` + "\n" + `{"a": 2, "sum": 5}` + "\n" + `{"a": 3, "sum": 6}` + "\n"
	if err := os.WriteFile(path, []byte(answers), 0o600); err != nil {
		t.Fatal(err)
	}
	type sum struct{ A, Sum int }
	twice := func(c sum) error {
		if 2*c.A != c.Sum {
			return errors.New("another sum")
		}
		return nil
	}
	t.Setenv("WATA_FORGET", "1")
	Each(t, "sums", twice)
	const left = `{"a": 1, "sum": 2}` + "\n" + `{"a": 3, "sum": 6}` + "\n"
	if kept, err := os.ReadFile(path); err != nil || string(kept) != left {
		t.Errorf("what is left is %q, %v", kept, err)
	}
	// Read with other words, they are kept with their own.
	var read []int
	Each(t, "sums", func(c sum) error { read = append(read, c.Sum); return twice(sum{c.A, 2 * c.A}) }, Renamed{`"sum": 6`, `"sum": 7`})
	if kept, err := os.ReadFile(path); err != nil || string(kept) != left || !slices.Equal(read, []int{2, 7}) {
		t.Errorf("read as %v, what is left is %q, %v", read, kept, err)
	}
}

func TestACountIsGivenBackInPythonsWords(t *testing.T) {
	for now, was := range map[string]string{
		"its reference has 1 trade over 12 tested days: 30 trades over 10 days at least": "its reference has 1 trade(s) over 12 tested day(s): 30 trades over 10 days at least",
		"1 trade judged of the 10 it takes":                                              "1 trade(s) judged of the 10 it takes",
		"Broken after 42 trades, -71.77 %.":                                              "Broken after 42 trade(s), -71.77 %.",
		"stopped 3 processes during":                                                     "stopped 3 process(es) during",
		"1 of its days was recorded for less than its whole hours":                       "1 of its days were recorded for less than their whole hours",
		"+3.2 % in 12 trades over 3 days":                                                "+3.2 % in 12 trades over 3 days",
	} {
		if said := Uncounted(now); said != was {
			t.Errorf("%q is given back as %q, not %q", now, said, was)
		}
	}
}

func TestAPercentageAndAnAmountAreGivenBackInPythonsWords(t *testing.T) {
	for now, was := range map[string]string{
		"Better than 62.5% of 200 runs (95% is the bar).": "Better than 62.5 % of 200 runs (95 % is the bar).",
		"None% of them, -71.77%; 20 %; %s":                "None % of them, -71.77 %; 20 %; %s",
		"At €1,234.56, a turbo of €5. Not €None: 7 €":     "At 1,234.56 €, a turbo of 5 €. Not None €: 7 €",
		`{"detail": "At \u20ac10.00 at most"}`:            `{"detail": "At 10.00 \u20ac at most"}`,
	} {
		if said := Spaced(now); said != was {
			t.Errorf("%q is given back as %q, not %q", now, said, was)
		}
	}
}
