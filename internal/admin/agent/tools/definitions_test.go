package tools

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheDefinitionsBuiltInAreThePythons(t *testing.T) {
	reference.Each(t, "pieces", func(c struct {
		JSON string `json:"json"`
	}) error {
		want, err := pyjson.UnmarshalString(c.JSON)
		if err != nil {
			return err
		}
		got, err := pyjson.Unmarshal(definitions)
		if err != nil {
			return err
		}
		if string(pyjson.MustMarshal(got, pyjson.Style{})) != string(pyjson.MustMarshal(want, pyjson.Style{})) {
			return reference.Different("the definitions (python -m conformance.reference build)", "others", "today's")
		}
		return nil
	})
}

func TestTheListIsPythonsByteForByte(t *testing.T) {
	reference.Each(t, "definitions", func(c struct {
		State  json.RawMessage `json:"state"`
		Names  []string        `json:"names"`
		Digest string          `json:"digest"`
		Read   []string        `json:"read"`
		Review []string        `json:"review"`
	}) error {
		state, err := pyjson.Unmarshal(c.State)
		if err != nil {
			return err
		}
		flags := state.(*pyjson.Object)
		made, _ := build(t, &world{replies: &pyjson.Object{}}, flags, t.TempDir())
		var names, read, review []string
		var list []any
		for _, one := range made.Definitions() {
			name := one.Text("name")
			names, list = append(names, name), append(list, one)
			if made.IsRead(name) {
				read = append(read, name)
			}
			if made.ReviewsMay(name) {
				review = append(review, name)
			}
		}
		text, err := written(list)
		if err != nil {
			return err
		}
		switch {
		case !slices.Equal(names, c.Names):
			return fmt.Errorf("%s names\n got %v\nwant %v", c.State, names, c.Names)
		case !slices.Equal(read, c.Read):
			return fmt.Errorf("%s reads\n got %v\nwant %v", c.State, read, c.Read)
		case !slices.Equal(review, c.Review):
			return fmt.Errorf("%s a review may\n got %v\nwant %v", c.State, review, c.Review)
		case fmt.Sprintf("%x", sha256.Sum256([]byte(text))) != c.Digest:
			return fmt.Errorf("%s: the bytes differ", c.State)
		}
		return nil
	})
}

func TestAnEndpointThatLacksAToolAllowedIsRefused(t *testing.T) {
	_, err := New(Config{})
	if err == nil || err.Error()[:len("The research tools lack status, ")] != "The research tools lack status, " {
		t.Fatal(err)
	}
}
