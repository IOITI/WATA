package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func said(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true})) }

func digest(value any) string {
	sum := sha256.Sum256([]byte(said(value)))
	return hex.EncodeToString(sum[:])[:16]
}

func parsed(t *testing.T, text string) any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func differs(what, python, ours string) error {
	if python == ours {
		return nil
	}
	return fmt.Errorf("%s: Python says %.300s, Go %.300s", what, python, ours)
}

func TestTheCatalogIsPythons(t *testing.T) {
	entries := map[string][]any{}
	whole := &pyjson.Object{}
	for part, value := range Object().All() {
		switch list := value.(type) {
		case []*pyjson.Object:
			for _, one := range list {
				entries[part] = append(entries[part], one)
			}
		case []any:
			entries[part] = list
		}
		whole.Set(part, len(entries[part]))
	}
	reference.Each(t, "described", func(c struct {
		Part, Name, Digest string
		At                 int
	}) error {
		var entry any = whole
		if c.Part != "" {
			if c.At >= len(entries[c.Part]) {
				return fmt.Errorf("%s has no %s", c.Part, c.Name)
			}
			entry = entries[c.Part][c.At]
		}
		return differs(c.Part+" "+c.Name+" as "+said(entry), c.Digest, digest(entry))
	})
}

func TestWhereAParameterIsSet(t *testing.T) {
	reference.Each(t, "links", func(c struct{ Path, Link, Whole, Source, Kept string }) error {
		if err := differs(c.Path, c.Link, said(Link(c.Path, false))); err != nil {
			return err
		}
		if err := differs(c.Path+", its block", c.Whole, said(Link(c.Path, true))); err != nil {
			return err
		}
		return differs(c.Source, c.Kept, PathOf(c.Source))
	})
}

func TestWhatIsOutOfBounds(t *testing.T) {
	reference.Each(t, "bounds", func(c struct{ Path, Value, Refused string }) error {
		return differs(c.Path+" "+c.Value, c.Refused, Lookup(c.Path).OutOfBounds(parsed(t, c.Value)))
	})
}

func TestWhatChangedBetweenTwoVersions(t *testing.T) {
	reference.Each(t, "changes", func(c struct{ Before, After, Flat, Changes, Impact, Unknown string }) error {
		before, after := parsed(t, c.Before), parsed(t, c.After)
		if err := differs("read flat", c.Flat, digest(Flatten(after))); err != nil {
			return err
		}
		changes := Changes(before, after)
		found := []*pyjson.Object{}
		for _, change := range changes {
			found = append(found, change.Object())
		}
		if err := differs("changes", c.Changes, said(found)); err != nil {
			return err
		}
		if err := differs("impact", c.Impact, said(ImpactOf(changes).Object())); err != nil {
			return err
		}
		return differs("unknown", c.Unknown, said(Unknown(after)))
	})
}

func TestAValuePutInItsPlace(t *testing.T) {
	reference.Each(t, "placed", func(c struct{ Config, Path, Value, After string }) error {
		config := parsed(t, c.Config).(*pyjson.Object)
		if err := Place(config, c.Path, parsed(t, c.Value)); err != nil {
			return err
		}
		return differs(c.Path, c.After, said(config))
	})
	for _, broken := range []string{`{"trade": 5}`, `{"trade": {"rules": 5}}`, `{"trade": {"rules": [{"rule_type": "x", "rule_config": 5}]}}`} {
		if err := Place(parsed(t, broken).(*pyjson.Object), "trade.rules[x].rule_config.y", 1); err == nil {
			t.Errorf("a value was put in %s", broken)
		}
	}
}

func TestWhatWorksAgainstWhat(t *testing.T) {
	reference.Each(t, "warnings", func(c struct {
		Config, Warnings string
		Live             []string
	}) error {
		found := []*pyjson.Object{}
		for _, one := range Warnings(parsed(t, c.Config).(*pyjson.Object), c.Live) {
			found = append(found, one.Object())
		}
		return differs(c.Config, c.Warnings, said(found))
	})
}
