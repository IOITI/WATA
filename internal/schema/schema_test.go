package schema

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// asked is a schema, why it is none, and what is wrong with values by it.
type asked struct {
	Schema string    `json:"schema"`
	Kind   string    `json:"kind"`
	Why    string    `json:"why"`
	Values []checked `json:"values"`
}

// checked is what is wrong with a value, or why that could not be said.
type checked struct {
	Value   string `json:"value"`
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Text    string `json:"text"`
}

func document(text string) (any, error) {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", text, err)
	}
	return value, nil
}

func answer(c asked) error {
	contents, err := document(c.Schema)
	if err != nil {
		return err
	}
	s, err := Read(contents)
	if u := (*Unusable)(nil); errors.As(err, &u) {
		if u.Kind != c.Kind || c.Why != "" && u.Why != c.Why {
			return reference.Different(c.Schema, u.Kind+": "+u.Why, c.Kind+": "+c.Why)
		}
		return nil
	}
	if err != nil || c.Kind != "" {
		return reference.Different(c.Schema, err, c.Kind)
	}
	for _, one := range c.Values {
		if err := one.by(s); err != nil {
			return fmt.Errorf("by %s: %w", c.Schema, err)
		}
	}
	return nil
}

func (c checked) by(s *Schema) error {
	value, err := document(c.Value)
	if err != nil {
		return err
	}
	kind, message, text := "", "", ""
	wrong, unusable := (*Error)(nil), (*Unusable)(nil)
	switch err := s.Check(value); {
	case errors.As(err, &wrong):
		message, text = wrong.Message, wrong.Error()
	case errors.As(err, &unusable):
		kind = unusable.Kind
	case err != nil:
		return err
	}
	if kind != c.Kind || message != c.Message {
		return reference.Different(c.Value, kind+" "+message, c.Kind+" "+c.Message)
	}
	if c.Text != "" && text != c.Text { // which some questions leave out, it being long
		return reference.Different(c.Value, text, c.Text)
	}
	return nil
}

func TestAValueIsCheckedAsByJsonschema(t *testing.T) {
	for _, name := range []string{"checks", "words", "corners", "followed", "evaluated", "references"} {
		t.Run(name, func(t *testing.T) { reference.Each(t, name, answer) })
	}
}

func TestASignalIsWhatWATATakes(t *testing.T) {
	reference.Each(t, "signals", func(c struct {
		By string `json:"by"`
		checked
	}) error {
		if c.By == "webhook" {
			return c.checked.by(Webhook())
		}
		return c.checked.by(TradingAction())
	})
}

// The console calls tools itself, with whole numbers and lists of its own kinds.
func TestAValueTheCodeMadeIsCheckedAsOneRead(t *testing.T) {
	contents, err := document(`{"properties": {"limit": {"type": "integer", "maximum": 500}, "hours": {"type": "number"}, "runs": {"type": "array", "maxItems": 2}}}`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Read(contents)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Check(pyjson.Obj("limit", 200, "hours", 2, "runs", []string{"a", "b"})); err != nil {
		t.Error(err)
	}
	if err := s.Check(pyjson.Obj("limit", 501)); err == nil || err.Error() == "" {
		t.Error("a number over its most is let through")
	}
	if err := s.Check(pyjson.Obj("runs", []string{"a", "b", "c"})); err == nil {
		t.Error("a list too long is let through")
	}
}

func TestAReferenceIsNeverFollowedOutsideTheSchema(t *testing.T) {
	for _, outside := range []string{"http://watchlist_manager1:8081/watchlist/best", "file:///etc/passwd", "https://elsewhere.example/x"} {
		s, err := Read(pyjson.Obj("type", "object", "properties", pyjson.Obj("slug", pyjson.Obj("$ref", outside))))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Check(pyjson.Obj("slug", "smc")); kindOf(err) != "_WrappedReferencingError" {
			t.Errorf("%s: %v", outside, err)
		}
		if err := s.Check(pyjson.Obj("other", "smc")); err != nil {
			t.Errorf("%s, which nothing led to: %v", outside, err)
		}
	}
}

func TestSeveralGoroutinesCheckWithOneSchema(t *testing.T) {
	s, err := Read(pyjson.Obj("$ref", "#/$defs/a", "$defs", pyjson.Obj("a", pyjson.Obj("type", "string", "pattern", "^a+$"))))
	if err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			for range 50 {
				if err := s.Check("aa"); err != nil {
					t.Error(err)
				}
				if wrong := (*Error)(nil); !errors.As(s.Check("b"), &wrong) || wrong.Message != "'b' does not match '^a+$'" {
					t.Error(wrong)
				}
			}
		})
	}
	all.Wait()
}

func BenchmarkASignalIsChecked(b *testing.B) {
	signal := pyjson.Obj("action", "long", "indice", "us100", "signal_timestamp", "2026-10-13T14:03:00Z", "alert_timestamp", "2026-10-13T14:03:01Z")
	for b.Loop() {
		if err := Webhook().Check(signal); err != nil {
			b.Fatal(err)
		}
	}
}
