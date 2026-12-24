package nightly_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/nightly"
	"github.com/IOITI/wata/internal/pyjson"
)

// It looks at once, every five minutes, and as soon as it is woken; a look that fails is said, and the next one is made.
func TestItLooksEveryFiveMinutesOrOnceWoken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var looks []time.Duration
		var said bytes.Buffer
		began := time.Now()
		evenings := nightly.New(nightly.Options{
			Runs: backtests.New(backtests.Options{
				Folder: t.TempDir(), Config: "../../../etc/config_example.json", Log: slog.New(slog.DiscardHandler),
			}),
			Config: func() (*pyjson.Object, error) {
				looks = append(looks, time.Since(began))
				return nil, errors.New("config.json is being written")
			},
			Log: slog.New(slog.NewTextHandler(&said, nil)),
		})
		ctx, stop := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() {
			defer close(over)
			evenings.Keep(ctx)
		}()
		time.Sleep(7 * time.Minute)
		evenings.Wake()
		time.Sleep(6 * time.Minute)
		stop()
		<-over
		if want := []time.Duration{0, 5 * time.Minute, 7 * time.Minute, 12 * time.Minute}; !slices.Equal(looks, want) {
			t.Errorf("it looked after %v, not %v", looks, want)
		}
		if words := "The nightly backtests could not catch up: config.json is being written"; strings.Count(said.String(), words) != 4 {
			t.Errorf("it said %s", said.String())
		}
	})
}
