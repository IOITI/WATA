package paper_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/paper"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	example = "../../../etc/config_example.json"
	shadow  = "0123456789ab"
	rules   = `{"rules": [{"id": "0123456789ab", "name": "Cross", "script": {"id": "cccccccccccc", "version": 1, "sha256": "0"}, "libraries": [],
		"inputs": [], "alerts": [{"title": "Enter Long", "action": "long"}], "asset": {"provider": "capital", "key": "US100"}, "side": "ask",
		"bars": {"type": "range", "ticks": 60}, "indice": "us100", "mode": "shadow", "created_at": "2026-10-12T08:00:00Z"}]}`
)

func TestItLooksAtOnceThenEveryQuarterOfAnHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var looks []time.Duration
		var said bytes.Buffer
		began := time.Now()
		trading := &paper.Trading{
			Runs: backtests.New(backtests.Options{Folder: t.TempDir(), Config: example, Log: slog.New(slog.DiscardHandler)}),
			Config: func() (*pyjson.Object, error) {
				looks = append(looks, time.Since(began))
				return nil, errors.New("config.json is being written")
			},
			Log: slog.New(slog.NewTextHandler(&said, nil)),
		}
		ctx, stop := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() {
			defer close(over)
			trading.Keep(ctx)
		}()
		time.Sleep(31 * time.Minute)
		stop()
		<-over
		if want := []time.Duration{0, 15 * time.Minute, 30 * time.Minute}; !slices.Equal(looks, want) {
			t.Errorf("it looked after %v, not %v", looks, want)
		}
		if words := "Paper trading of the signal rules could not catch up: config.json is being written"; strings.Count(said.String(), words) != 3 {
			t.Errorf("it said %s", said.String())
		}
	})
}

// slowly gives a rule's signals once it is told to.
type slowly struct {
	backtests.Recorded

	reading, told chan struct{}
}

func (s *slowly) RaisedBy(context.Context, string, book.Days, int) ([]*pyjson.Object, error) {
	close(s.reading)
	<-s.told
	at := time.Date(2026, 10, 14, 8, 30, 0, 0, time.UTC)
	return []*pyjson.Object{pyjson.Obj(
		"id", 1, "bar_time", at, "raised_at", at.Add(time.Second), "action", "long", "script_version", 1, "price", 25000.5,
	)}, nil
}

func TestTwoAsksAtOnceMakeOneReport(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "rules.json"), []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	scripts := pine.NewScripts(root)
	runs := backtests.New(backtests.Options{
		Folder: filepath.Join(root, "backtests"), Config: example, Scripts: scripts, Queued: 10, Longest: 365, Log: log,
		Now: func() time.Time { return time.Date(2026, 10, 19, 20, 0, 0, 0, time.UTC) },
	})
	signals := &slowly{reading: make(chan struct{}), told: make(chan struct{})}
	trading := &paper.Trading{
		Runs: runs, Requests: &backtests.Requests{Runs: runs, Book: signals, Zone: time.UTC}, Rules: pine.NewRules(scripts), Log: log,
		Config: func() (*pyjson.Object, error) { return pyjson.Obj(), nil },
	}
	first := make(chan error)
	go func() { first <- trading.AskReport(t.Context(), shadow) }()
	select {
	case <-signals.reading:
	case err := <-first:
		t.Fatalf("the first was not asked for: %v", err)
	}
	// The first reads the rule's signals meanwhile: the second is refused, not queued as well.
	if err := trading.AskReport(t.Context(), shadow); err == nil || err.Error() != "Its report is being made already" {
		t.Errorf("the second is answered %v", err)
	}
	close(signals.told)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if _, waiting := runs.Line(); len(waiting) != 1 {
		t.Errorf("%d reports are asked for", len(waiting))
	}
}
