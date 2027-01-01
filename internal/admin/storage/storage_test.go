package storage

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func put(t *testing.T, folder, name, text string) {
	t.Helper()
	path := filepath.Join(folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func watching(folder string, at time.Time) *Watch {
	return &Watch{
		ConfigPath: filepath.Join(folder, "config.json"), Prices: filepath.Join(folder, "prices"),
		State: filepath.Join(folder, "state"), Root: filepath.Join(folder, "disk"),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return at },
	}
}

func TestThePageShowsAndSaysWhatPythonsDid(t *testing.T) {
	reference.Each(t, "watched", func(c struct {
		Files                                map[string]*string
		Now, Asked, Overview                 string
		Horizons                             []int64
		Refused, Projection, Said, Published *string
		Told                                 []string
	}) error {
		folder := t.TempDir()
		for name, text := range c.Files {
			if text != nil {
				put(t, folder, name, *text)
			}
		}
		at, err := time.Parse(time.RFC3339, c.Now)
		if err != nil {
			t.Fatal(err)
		}
		watch := watching(folder, at.UTC())
		told, published := []string{}, []any{}
		watch.Notify = func(_ context.Context, text string) error {
			told = append(told, text)
			return errors.New("no queue")
		}
		watch.Publish = func(kind string, data *pyjson.Object) { published = append(published, []any{kind, data}) }
		given := c.Files["config.json"]

		if got := written(watch.Overview()); got != c.Overview {
			return reference.Different(written(c.Files), got, c.Overview)
		}
		asked, err := pyjson.UnmarshalString(c.Asked)
		if err != nil {
			t.Fatal(err)
		}
		found, err := watch.Projection(asked.(*pyjson.Object), c.Horizons)
		switch {
		case err != nil && (c.Refused == nil || err.Error() != *c.Refused):
			return reference.Different(written(c.Files)+c.Asked, err.Error(), c.Refused)
		case err == nil && (c.Projection == nil || written(found) != *c.Projection):
			return reference.Different(written(c.Files)+c.Asked, written(found), c.Projection)
		}
		if err := watch.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		if written(told) != written(c.Told) {
			return reference.Different(deref(given), told, c.Told)
		}
		if got := written(published); got != *c.Published {
			return reference.Different(deref(given), got, *c.Published)
		}
		said := c.Files["state/said.json"]
		if after, err := os.ReadFile(filepath.Join(folder, "state", saidFile)); err == nil {
			text := string(after)
			said = &text
		}
		if deref(said) != deref(c.Said) {
			return reference.Different("said.json", deref(said), deref(c.Said))
		}
		return nil
	}, reference.Renamed{Was: "build; never pruned by WATA.", Is: "build; a cleanup takes what nothing used for a day."})
}

func deref(text *string) string {
	if text == nil {
		return "(none)"
	}
	return *text
}

func TestThePointsDrawnArePythons(t *testing.T) {
	reference.Each(t, "picked", func(c struct {
		Length, Most int
		Picked       []int
	}) error {
		kept := make([]disk.Kept, c.Length)
		for i := range kept {
			kept[i].Sample = pyjson.Obj("n", i)
		}
		got := []int{}
		for _, one := range thinned(kept, c.Most) {
			n, _ := pyjson.Whole(one.Sample.Get("n"))
			got = append(got, int(n))
		}
		if written(got) != written(c.Picked) {
			return reference.Different(written(c), got, c.Picked)
		}
		return nil
	})
}

// given is a WATA made up for the cleanups: what watadeploy says, what the backtests hold, whether a study runs.
type given struct{ all *pyjson.Object }

func (g given) in(name string) *pyjson.Object {
	found, _ := g.all.Get(name).(*pyjson.Object)
	return found
}
func (g given) Status() *pyjson.Object { return g.all.In("status") }
func (g given) Applying(*pyjson.Object) *pyjson.Object {
	return g.in("applying")
}
func (g given) CleanupWaiting(*pyjson.Object) *pyjson.Object { return g.in("waiting") }
func (g given) AskCleanup(by string) (*pyjson.Object, error) {
	if why := g.all.Text("refusing"); why != "" {
		return nil, refuse.NotPossiblef("%s", why)
	}
	return pyjson.Obj("id", "c2", "action", "cleanup", "asked_by", by), nil
}
func (g given) Storage() *pyjson.Object           { return g.all.In("storage") }
func (g given) ClearAnswers() (int, int64, error) { return 3, 1234, nil }
func (g given) DeleteFormer() int                 { return 2 }
func (g given) UnderWay() int {
	n, _ := pyjson.Whole(g.all.Get("under_way"))
	return int(n)
}
func (g given) Busy() bool { return g.all.Get("studying") == true }

func TestTheCleanupsAreOfferedAndDoneAsPythons(t *testing.T) {
	kinds := map[string]refuse.Kind{"InvalidRequest": refuse.Invalid, "NotPossible": refuse.NotPossible}
	reference.Each(t, "offered", func(c struct {
		Given, Action, Offers string
		Done, Refused, Kind   *string
	}) error {
		read, err := pyjson.UnmarshalString(c.Given)
		if err != nil {
			t.Fatal(err)
		}
		made := given{read.(*pyjson.Object)}
		folder := t.TempDir()
		if latest := made.in("latest"); latest != nil {
			put(t, folder, "disk/latest.json", written(latest))
		}
		cleanups := &Cleanups{Watch: watching(folder, time.Now()), Studies: made}
		if made.all.Get("releases") == true {
			cleanups.Releases = made
		}
		if made.all.Get("backtests") == true {
			cleanups.Backtests = made
		}
		if got := written(cleanups.Offers()); got != c.Offers {
			return reference.Different(c.Given, got, c.Offers)
		}
		done, err := cleanups.Run(c.Action, "the Disk page, 10.0.0.1")
		switch {
		case err != nil && (c.Refused == nil || err.Error() != *c.Refused || !refuse.Is(err, kinds[*c.Kind])):
			return reference.Different(c.Action+c.Given, err.Error(), c.Refused)
		case err == nil && (c.Done == nil || written(done) != *c.Done):
			return reference.Different(c.Action+c.Given, written(done), c.Done)
		}
		return nil
	})
}
