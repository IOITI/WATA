package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	trialScript = `//@version=6
indicator("Runner check")
plot(ta.sma(close, 3), "Average")
alertcondition(close > close[1], title = "Up", message = '{"action": "long"}')
`
	trialBars = 50
)

// Try runs the runner of this installation once, confined as the engine runs it, on made-up bars, and says what came of
// it: how an image is checked, and a server.
func Try(ctx context.Context, node, program string, log *slog.Logger) (*pyjson.Object, error) {
	found, there := FindNode(node)
	if !there {
		return nil, fmt.Errorf("No Node (%s) here", pytext.Repr(node))
	}
	if file, err := os.Stat(program); err != nil || !file.Mode().IsRegular() {
		return nil, fmt.Errorf("No runner at %s: package.sh builds it (npm run build:runner in admin_ui)", program)
	}
	none := func(context.Context, Ask) ([]bars.Candle, error) {
		return nil, errors.New("No other series in a check")
	}
	runner := New(Command(found, program, 256), Options{Timeout: 30 * time.Second, Series: none, Log: log})
	defer runner.Stop()
	versions, err := runner.Start(ctx)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(trialScript))
	script := &pine.Program{Source: trialScript, Rule: pine.Rule{
		Asset: pine.Asset{Provider: pine.Capital, Key: "US100"}, Side: bars.BidSide, Bars: pine.Bars{Kind: pine.TimeBars, Timeframe: "1"},
		Script: pine.Pin{SHA256: hex.EncodeToString(digest[:])},
	}}
	loaded, err := runner.Load(ctx, &Load{Rule: "runnercheck0", Program: script, Bars: trialMade(trialBars)})
	if err != nil {
		return nil, err
	}
	if loaded.Bars != trialBars || len(loaded.Alerts) == 0 {
		return nil, fmt.Errorf("The runner answered, but not what the check expects: %s", pytext.Str(loaded.Said))
	}
	return pyjson.Obj("runner", versions.Object(), "bars", loaded.Bars, "alerts", len(loaded.Alerts), "milliseconds", loaded.Milliseconds), nil
}

// trialMade are bars of a minute that rise.
func trialMade(count int64) []bars.Candle {
	const minute = 60_000
	var up []bars.Candle
	for i := range count {
		open := 100 + float64(i)
		up = append(up, bars.Candle{
			OpenTime: i * minute, OHLC: bars.OHLC{Open: open, High: open + 1, Low: open - 1, Close: open + float64(i%3)},
			Volume: 1, CloseTime: (i + 1) * minute,
		})
	}
	return up
}
