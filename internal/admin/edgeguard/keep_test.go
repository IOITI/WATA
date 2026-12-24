package edgeguard

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// counted is a database that says how many times it was judged from, and holds nothing.
type looked struct{ judged atomic.Int32 }

func (c *looked) ResumedAt(context.Context) (time.Time, error) {
	c.judged.Add(1)
	return time.Time{}, nil
}
func (c *looked) ClosedSince(context.Context, time.Time, []string) ([]*pyjson.Object, error) {
	return nil, nil
}
func (c *looked) RulesClosedSince(context.Context, []string, time.Time) ([]*pyjson.Object, error) {
	return nil, nil
}
func (c *looked) Pause(context.Context, time.Time, time.Time) (bool, error) { return false, nil }

func watching(t *testing.T, records Records, from time.Time) *Watch {
	t.Helper()
	config, err := filepath.Abs("../../../etc/config_example.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config); err != nil {
		t.Fatal(err)
	}
	folder, started := t.TempDir(), time.Now()
	return &Watch{
		Runs: backtests.New(backtests.Options{Folder: folder, Config: config, Log: slog.New(slog.DiscardHandler)}), Records: records,
		Rules: pine.NewRules(pine.NewScripts(t.TempDir())), ConfigPath: config, Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return from.Add(time.Since(started)) },
	}
}

func TestJudgesOftenWhileTheMarketIsOpenAndSeldomOtherwise(t *testing.T) {
	for name, one := range map[string]struct {
		from  time.Time
		every time.Duration
	}{
		// The example's hours are 8 to 22 in Paris, on a Monday.
		"open":   {time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC), 30 * time.Second},
		"closed": {time.Date(2026, 12, 21, 22, 0, 0, 0, time.UTC), 15 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				records := &looked{}
				watch := watching(t, records, one.from)
				ctx, stop := context.WithCancel(t.Context())
				done := make(chan struct{})
				go func() { defer close(done); watch.Keep(ctx) }()
				for turn := int32(1); turn <= 3; turn++ {
					synctest.Wait()
					if got := records.judged.Load(); got != turn {
						t.Fatalf("judged %d times, not %d", got, turn)
					}
					time.Sleep(one.every - time.Millisecond)
					synctest.Wait()
					if got := records.judged.Load(); got != turn {
						t.Fatalf("judged %d times before its time, not %d", got, turn)
					}
					time.Sleep(time.Millisecond)
				}
				stop()
				<-done
			})
		})
	}
}

func TestGivesAJudgementAgainWhileItIsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		records := &looked{}
		watch := watching(t, records, time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC))
		judge := func(want int32) {
			t.Helper()
			if _, err := watch.Judgements(t.Context(), Fresh); err != nil {
				t.Fatal(err)
			}
			if got := records.judged.Load(); got != want {
				t.Fatalf("judged %d times, not %d", got, want)
			}
		}
		judge(1)
		time.Sleep(Fresh - time.Millisecond)
		judge(1)
		time.Sleep(time.Millisecond)
		judge(2)
	})
}
