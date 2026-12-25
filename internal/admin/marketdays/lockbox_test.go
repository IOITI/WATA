package marketdays_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/research/experiments"
)

// A session of the lock box is never noted, the one the same service notes without it.
func TestADayOfTheLockBoxIsNeverNoted(t *testing.T) {
	markettest.Pythons(t)
	noted := 0
	reference.Each(t, "service", func(c struct {
		World, Calls string
		Answers      []string
		Files        string
	}) error {
		folder := t.TempDir()
		world := decoded(t, c.World).(*pyjson.Object)
		config := filepath.Join(folder, "config.json")
		if err := os.WriteFile(config, pyjson.MustMarshal(world.Get("config"), pyjson.Style{}), 0o600); err != nil {
			return err
		}
		now, _, err := pytime.Parse(world.Text("now"))
		if err != nil {
			return err
		}
		var box *experiments.LockBox
		service := marketdays.New(marketdays.Options{
			Backtests: filepath.Join(folder, "backtests"), ConfigPath: config,
			Reader: prices{world.In("held")}, Runs: runs{world.In("runs"), world.In("paper")},
			Configurations: func(context.Context) (*pyjson.Object, error) { return pyjson.Obj("items", world.Get("items")), nil },
			Rules:          func() ([]*pyjson.Object, error) { return nil, nil },
			LockBox:        func() *experiments.LockBox { return box },
			Clock:          func() time.Time { return now }, News: market.News(), Days: market.Days(),
			Log: slog.New(slog.DiscardHandler), Redact: func(text string) string { return text },
		})
		for back := range 12 {
			day := pytime.DateOf(now).Add(-back)
			note := marketdays.NoteAsked{Note: daynotes.Note{By: "claude:mac", Day: day, Window: "day", Causes: []string{"gap"}, Text: "a note"}}
			box = &experiments.LockBox{From: day, To: &day}
			_, locked := service.AddNote(t.Context(), note)
			box = nil
			if _, err := service.AddNote(t.Context(), note); err != nil {
				continue // no session that day
			}
			noted++
			if locked == nil || !strings.HasPrefix(locked.Error(), "A day of the lock box is never noted") {
				t.Errorf("%s of the lock box noted: %v", day, locked)
			}
			break
		}
		return nil
	})
	if noted == 0 {
		t.Error("no world had a session to note")
	}
}
