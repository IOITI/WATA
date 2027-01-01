package releases

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func keep(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Python remembers a word as said before it asks Telegram to take it: refused, it is never said.
func TestWhatTelegramDidNotTakeIsSaidAgainUntilItIsTaken(t *testing.T) {
	s := serve(t)
	taken, refused, tried := []string{}, true, 0
	s.Notify = func(_ context.Context, text string) error {
		if tried++; refused {
			return errors.New("refused")
		}
		taken = append(taken, text)
		return nil
	}
	look := func() {
		t.Helper()
		if err := s.look(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	s.says(t, `{"newest": "0.61.0", "last": {"id": "a", "done": true, "finished_at": "2026-10-30T23:00:00+00:00"}}`)
	look()
	look() // not at each look of five seconds
	if tried != 1 {
		t.Errorf("Telegram was asked %d times at once", tried)
	}
	// Another came since: both are said, and the first is no less news for being an hour older by then.
	s.says(t, `{"newest": "0.61.0", "last": {"id": "a", "done": true, "finished_at": "2026-10-30T23:00:00+00:00"},
		"cleanup": {"id": "c", "finished_at": "2026-10-30T23:00:30+00:00"}}`)
	s.now = s.now.Add(tellAgain)
	look()
	s.now, refused = s.now.Add(tellAgain), false
	look()
	if len(taken) != 2 || tried != 5 {
		t.Errorf("%d of the messages were taken, in %d tries: %q", len(taken), tried, taken)
	}
	s.now = s.now.Add(tellAgain)
	look()
	if len(taken) != 2 {
		t.Errorf("said twice: %q", taken)
	}
}

// What waits for the evening is said that evening, even when Telegram did not take it at first.
func TestAReminderNotTakenIsStillDueThatEvening(t *testing.T) {
	s := serve(t)
	keep(t, s.ConfigPath, hours)
	refusals := 1
	s.Notify = func(_ context.Context, text string) error {
		if refusals--; refusals >= 0 {
			return errors.New("refused")
		}
		s.said = append(s.said, text)
		return nil
	}
	s.now = friday
	s.says(t, `{`+waits+`}`)
	for range 3 {
		if err := s.look(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.now = s.now.Add(time.Minute)
	}
	if len(s.said) != 1 {
		t.Errorf("said: %q", s.said)
	}
}

// Python says nothing of a deploy, nor to the pages, while config.json holds no object.
func TestAnOddConfigurationKeepsNothingFromBeingSaid(t *testing.T) {
	for _, config := range []string{"[]", "null", "5", `{"trade": 5}`, `{"trade": {"config": {"general": "x"}, "rules": 7}}`} {
		s := serve(t)
		keep(t, s.ConfigPath, config)
		s.says(t, `{`+waits+`, "last": {"id": "a", "done": true, "finished_at": "2026-10-30T23:00:00+00:00"}}`)
		if said := s.hears(t); len(said) != 1 {
			t.Errorf("over %s: %q", config, said)
		}
	}
}

// Those that Telegram did not take are forgotten, and nothing else.
func TestOnlyWhatWasNotTakenIsForgotten(t *testing.T) {
	names := remembered(object(t, `{"applies": ["a", "b"]}`), "applies")
	if names.first("a") || !names.first("c") {
		t.Fatal("what is remembered is new, or what is new remembered")
	}
	names.without("c")()
	if !slices.Equal(names.newest(), []any{"a", "b"}) || !names.first("c") {
		t.Errorf("remembered: %v", names.newest())
	}
}

// An apply that stopped before it moved anything, the database not copied, was said to be applied in part.
func TestWhatStoppedBeforeItMovedAnythingIsNotSaidAppliedInPart(t *testing.T) {
	const why = "Nothing was replaced: the database could not be copied first"
	for steps, want := range map[string]string{
		`{"container": "admin1", "state": "skipped"}, {"container": "trader1", "state": "held"}`: "0.61.0 not applied",
		``: "0.61.0 not applied",
		`{"container": "admin1", "state": "ready"}, {"container": "trader1", "state": "skipped"}`: "0.61.0 applied only in part",
		`{"container": "admin1", "state": "not_ready"}`:                                           "0.61.0 applied only in part",
	} {
		said := outcome(object(t, `{"kind": "apply", "version": "0.61.0", "by": "the System page", "error": "`+why+`", "steps": [`+steps+`]}`))
		if !strings.HasPrefix(said, "⚠️ WATA: "+want+", by the System page\n") || !strings.HasSuffix(said, "\n"+why) {
			t.Errorf("%s: %q", steps, said)
		}
	}
}
