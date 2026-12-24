package pattern

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func read(t *testing.T, document string) string {
	t.Helper()
	value, err := pyjson.UnmarshalString(document)
	if err != nil {
		t.Fatal(err)
	}
	return value.(string)
}

func TestAnExpressionIsOneWhereItIsToPython(t *testing.T) {
	type question struct {
		Pattern string `json:"pattern"`
		Kind    string `json:"kind"`
	}
	reference.Each(t, "expressions", func(c question) error {
		_, err := Read(read(t, c.Pattern))
		kind := ""
		if invalid := (*Invalid)(nil); errors.As(err, &invalid) {
			kind = invalid.Kind
		} else if err != nil {
			return fmt.Errorf("%s: %w", c.Pattern, err)
		}
		if strings.Contains(c.Pattern, "\\N{") && kind == "" {
			return nil // whether there is a character of that name is for Python to say
		}
		if kind != c.Kind {
			return reference.Different(c.Pattern, fmt.Sprintf("%q (%v)", kind, err), fmt.Sprintf("%q", c.Kind))
		}
		return nil
	})
}

// Go looks for no more than what is taken once and for all, a character after the other.
var refusedAloud = regexp.MustCompile(`\(\?<?[=!]|\\[1-9]|\(\?P=|\(\?\(|\(\?>|[*+?}]\+|\$.|\(\?a\).*\(\?u:`)

func TestItIsFoundWherePythonFindsIt(t *testing.T) {
	type question struct {
		Pattern string   `json:"pattern"`
		ASCII   bool     `json:"ascii"`
		Texts   [][2]any `json:"texts"`
	}
	asked, refused := 0, 0
	reference.Each(t, "searches", func(c question) error {
		c.Pattern = read(t, c.Pattern)
		p, err := Read(c.Pattern)
		if err != nil {
			return fmt.Errorf("%q: %w", c.Pattern, err)
		}
		for _, one := range c.Texts {
			text := read(t, one[0].(string))
			got, err := p.Search(text)
			asked++
			if unsupported := (*Unsupported)(nil); errors.As(err, &unsupported) {
				if refused++; p.unsupported != nil && !refusedAloud.MatchString(c.Pattern) || p.unsupported == nil && !c.ASCII {
					return fmt.Errorf("%q in %q: %w", c.Pattern, text, err)
				}
				continue
			}
			if got != one[1].(bool) {
				return reference.Different(fmt.Sprintf("%q in %q", c.Pattern, text), got, one[1])
			}
		}
		return nil
	})
	if refused*3 > asked {
		t.Errorf("%d of %d searches were refused", refused, asked)
	}
}

func TestWhatPythonReadsOtherwiseSince314(t *testing.T) {
	type question struct {
		Pattern string   `json:"pattern"`
		Kind    string   `json:"kind"`
		Texts   [][2]any `json:"texts"`
	}
	reference.Each(t, "newer", func(c question) error {
		p, err := Read(c.Pattern)
		if (err != nil) != (c.Kind != "") {
			return reference.Different(c.Pattern, err, c.Kind)
		}
		for _, one := range c.Texts {
			if got, err := p.Search(one[0].(string)); err != nil || got != one[1].(bool) {
				return reference.Different(fmt.Sprintf("%q in %q", c.Pattern, one[0]), fmt.Sprint(got, err), one[1])
			}
		}
		return nil
	})
	p, err := Read(`^\B\z`) // the image's answers are not kept here
	if err != nil {
		t.Fatal(err)
	}
	if found, err := p.Search(""); !found || err != nil {
		t.Errorf(`^\B\z in an empty text: %v, %v`, found, err)
	}
}

func TestWhatGoCannotLookForIsRefusedAloud(t *testing.T) {
	for _, one := range []struct{ pattern, text string }{
		{`^(?!a)b`, "b"}, {`(?<=a)b`, "ab"}, {`(a)\1`, "aa"}, {`(?P<n>a)(?P=n)`, "aa"}, {`(a)?(?(1)b|c)`, "ab"}, {`(?>a*)b`, "aab"},
		{`a++b`, "aab"}, {`\N{DIGIT ONE}`, "1"}, {`[\N{DIGIT ONE}-9]`, "1"}, {`(?i)é`, "é"}, {`(?P<né>a)`, "a"}, {`a$b`, "ab"}, {`(?:a$)*`, "a"},
		{`a{1001}`, "a"}, {`\bé`, "é"}, {`(?i)[à-ü]`, "a"}, {`(?a)(?u:\w)`, "a"}, {`.`, "\U0010ffff"},
	} {
		p, err := Read(one.pattern)
		if err != nil {
			t.Errorf("%s is one to Python: %v", one.pattern, err)
			continue
		}
		unsupported := (*Unsupported)(nil)
		if found, err := p.Search(one.text); found || !errors.As(err, &unsupported) {
			t.Errorf("%s in %q: %v, %v", one.pattern, one.text, found, err)
		} else if err.Error() == "not looked for in Go: " {
			t.Errorf("%s: no reason is given", one.pattern)
		}
	}
}

func TestExpressionsTooDeepAreRefused(t *testing.T) {
	var deep [2]string
	for i, n := range []int{100, 5000} {
		for range n {
			deep[i] = "(" + deep[i] + ")"
		}
	}
	if _, err := Read(deep[0]); err != nil {
		t.Error(err)
	}
	invalid := (*Invalid)(nil)
	if _, err := Read(deep[1]); !errors.As(err, &invalid) || invalid.Kind != "RecursionError" {
		t.Errorf("5000 groups in one another: %v", err)
	}
}

// A group's number that no expression can have is refused where it is read, before what follows is.
func TestAGroupsNumberTooLargeIsRefusedAtOnce(t *testing.T) {
	for _, number := range []string{"1073741823", "0099999999999999999999"} {
		_, err := Read("(?(" + number + ")a)a{1,4294967295}")
		var invalid *Invalid
		if !errors.As(err, &invalid) || invalid.Kind != "PatternError" || invalid.Error() != "invalid group reference "+strings.TrimLeft(number, "0") {
			t.Errorf("%s: %v", number, err)
		}
	}
}
