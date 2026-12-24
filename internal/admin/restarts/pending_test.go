package restarts

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func moment(t *testing.T, text *string) time.Time {
	t.Helper()
	if text == nil {
		return time.Time{}
	}
	at, _, err := pytime.Parse(*text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value.(*pyjson.Object)
}

func TestTheChangesAServiceRunsWithoutAreTheConsoles(t *testing.T) {
	reference.Each(t, "pending", func(c struct {
		Started *string `json:"started"`
		Journal string  `json:"journal"`
		Config  string  `json:"config"`
		Written *string `json:"written"`
		Want    map[string]struct {
			Paths   []string `json:"paths"`
			Outside bool     `json:"outside"`
		} `json:"want"`
	}) error {
		journal, err := pyjson.UnmarshalString(c.Journal)
		if err != nil {
			return err
		}
		saves := saves(journal.([]any), object(t, c.Config), moment(t, c.Written))
		for service, want := range c.Want {
			got := saves.Since(service, moment(t, c.Started))
			if !slices.Equal(got.Paths, want.Paths) || got.Outside != want.Outside {
				return reference.Different(fmt.Sprintf("what %s runs without, by %s and %s", service, c.Journal, c.Config), got, want)
			}
			if got.Any() != (len(want.Paths) > 0 || want.Outside) {
				return reference.Different("whether "+service+" needs a restart", got.Any(), want)
			}
		}
		return nil
	})
}

func TestAPageIsGivenEmptyListsAndNoNull(t *testing.T) {
	if got := string(pyjson.MustMarshal(Pending{}.Object(), pyjson.Style{})); got != `{"paths": [], "outside": false}` {
		t.Errorf("nothing pending is %s", got)
	}
}
