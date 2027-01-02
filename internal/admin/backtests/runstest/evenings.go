package runstest

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/nightly"
	"github.com/IOITI/wata/internal/admin/paper"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// evenings makes what asks the service for runs by itself. Their steps have each look again when it is told to.
func (l *Living) evenings(log *slog.Logger) {
	requests := l.reading(l.holds, time.UTC)
	config := func() (*pyjson.Object, error) { return jsonfile.Object(filepath.Join(l.root, "config.json")) }
	l.paper = &paper.Trading{
		Runs: l.Runs, Requests: requests, Book: l.holds, Rules: pine.NewRules(pine.NewScripts(filepath.Join(l.root, "ta"))), Config: config, Log: log,
	}
	l.nightly = nightly.New(nightly.Options{
		Runs: l.Runs, Requests: requests, Config: config, Log: log,
		Say: func(_ context.Context, text string) error {
			l.hear("said " + reference.Spaced(text))
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.mute != "" {
				return errors.New(l.mute)
			}
			return nil
		},
		Judged: func() ([]string, error) {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.judged == nil {
				return nil, errors.New("no verdict can be read")
			}
			return l.judged, nil
		},
	})
}

func whether(of *pyjson.Object, key string) *bool {
	if found, is := of.Get(key).(bool); is {
		return &found
	}
	return nil
}

// ofTheEvenings are the steps of the days on paper and of the configurations made again each evening.
var ofTheEvenings = map[string]do{
	"holds": func(l *Living, given *pyjson.Object) (any, error) {
		l.holds.of = given.In("database")
		return nil, nil
	},
	"mute": func(l *Living, given *pyjson.Object) (any, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.mute = given.Text("why")
		return nil, nil
	},
	"verdicts": func(l *Living, given *pyjson.Object) (any, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.judged = texts(given, "runs")
		return nil, nil
	},

	"paper_look": func(l *Living, _ *pyjson.Object) (any, error) { return l.paper.CatchUp(context.Background()) },
	"ask_report": func(l *Living, given *pyjson.Object) (any, error) {
		return nil, l.paper.AskReport(context.Background(), given.Text("owner"))
	},
	"live_days": func(l *Living, _ *pyjson.Object) (any, error) { return l.paper.LiveDays(context.Background()) },

	"nightly_look": func(l *Living, _ *pyjson.Object) (any, error) { return l.nightly.CatchUp(context.Background()) },
	"nightly_due":  func(l *Living, _ *pyjson.Object) (any, error) { return l.nightly.Due() },
	"configurations": func(l *Living, given *pyjson.Object) (any, error) {
		return l.nightly.Configurations(given.Get("every_run") == true)
	},
	"configuration": func(l *Living, given *pyjson.Object) (any, error) { return l.nightly.Page(given.Text("configuration")) },
	"change_configuration": func(l *Living, given *pyjson.Object) (any, error) {
		of := given.In("changes")
		change := nightly.Change{AsRuns: of.Has("name") && of.Get("name") == nil}
		if name, is := of.Get("name").(string); is {
			change.Name = &name
		}
		if set := of.In("nightly"); set != nil {
			change.Nightly = &nightly.Switch{On: whether(set, "on"), Telegram: whether(set, "telegram")}
			if set.Has("from") {
				change.Nightly.From = new(day(set, "from"))
			}
		}
		return l.nightly.Update(given.Text("configuration"), change)
	},
	// Its answer shows the run it asked for, which the line may take at once: the page is looked at once all is quiet.
	"extend_configuration": func(l *Living, given *pyjson.Object) (any, error) {
		_, err := l.nightly.BringUpToDate(context.Background(), given.Text("configuration"))
		return nil, err
	},
	"replaced": func(l *Living, given *pyjson.Object) (any, error) {
		return l.Configurations.Replaced(given.Text("run")), nil
	},
}
