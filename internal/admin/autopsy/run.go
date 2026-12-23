package autopsy

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"slices"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// File is where a run's autopsy is kept, in its folder.
const File = "autopsy.json"

// Runs is what an autopsy reads of the backtests' runs, and where it is kept.
type Runs interface {
	// Kept is a file kept beside a run, nil when there is none.
	Kept(runID, file string) *pyjson.Object
	Keep(runID, file string, content *pyjson.Object) error
	Request(runID string) (*pyjson.Object, error)
	// State is where a run stands: "done" once finished.
	State(runID string) (string, error)
	Settings(runID string) (*pyjson.Object, error)
	Trades(runID string) ([]*pyjson.Object, error)
	Days(runID string) ([]*pyjson.Object, error)
	// Signals are refused (refuse.NotPossible) for a run without them.
	Signals(runID string) ([]*pyjson.Object, error)
}

// Bars reads the minute bars of an asset on a day, where the Data pages read them.
type Bars func(ctx context.Context, provider, key string, day pytime.Date) ([]Bar, error)

// LockBox says whether a period holds days kept for a candidate's final check.
type LockBox interface {
	InLockBox(first, last pytime.Date) bool
}

// Seed is the seed of the draws of a run: the same each time it is worked out.
func Seed(runID string) int64 { return seedOf("autopsy:" + runID) }

// TailSeed is the seed of the draws of a run's tail (Tail).
func TailSeed(runID string) int64 { return seedOf(runID) }

func seedOf(text string) int64 {
	digest := sha256.Sum256([]byte(text))
	return int64(binary.BigEndian.Uint32(digest[:4]))
}

// Run is a finished run of one combination's autopsy, worked out once and kept; refused for a run on the lock box, what
// a candidate is finally checked on never being looked into first. lockBox may be nil.
func Run(ctx context.Context, runs Runs, bars Bars, lockBox LockBox, runID string) (*pyjson.Object, error) {
	if kept := runs.Kept(runID, File); kept != nil && pyjson.Equal(kept.Get("version"), int64(Version)) {
		return kept, nil
	}
	request, err := runs.Request(runID)
	if err != nil {
		return nil, err
	}
	finished := request.Get("kind") == "run"
	if finished {
		state, err := runs.State(runID)
		if err != nil {
			return nil, err
		}
		finished = state == "done"
	}
	if !finished {
		return nil, refuse.NotPossiblef("Only a finished run of one combination has an autopsy")
	}
	day := func(value any) (pytime.Date, error) {
		text, _ := value.(string)
		return pytime.ParseDate(text)
	}
	first, err := day(request.Get("from"))
	if err != nil {
		return nil, err
	}
	last, err := day(request.Get("to"))
	if err != nil {
		return nil, err
	}
	if lockBox != nil && lockBox.InLockBox(first, last) {
		return nil, refuse.NotPossiblef("This run holds days of the lock box: kept for a candidate's final check, never looked into first")
	}
	asset := object(object(request.Get("chart")).Get("asset"))
	settings, err := runs.Settings(runID)
	if err != nil {
		return nil, err
	}
	trades, err := runs.Trades(runID)
	if err != nil {
		return nil, err
	}
	runDays, err := runs.Days(runID)
	if err != nil {
		return nil, err
	}
	signals, err := runs.Signals(runID)
	if refuse.Is(err, refuse.NotPossible) {
		// Without its signals, a trade's features are read up to the moment it was decided.
		signals = nil
	} else if err != nil {
		return nil, err
	}
	var traded []string
	for _, trade := range trades {
		if name, _ := trade.Get("day").(string); name != "" {
			traded = append(traded, name)
		}
	}
	slices.Sort(traded)
	provider, _ := asset.Get("provider").(string)
	key, _ := asset.Get("key").(string)
	byDay := map[string][]Bar{}
	for _, name := range slices.Compact(traded) {
		date, err := pytime.ParseDate(name)
		if err == nil {
			var found []Bar
			// A day the index cannot be read for: its trades are described without it.
			if found, err = bars(ctx, provider, key, date); err == nil {
				byDay[name] = found
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	found, err := Of(trades, signals, runDays, func(name string) []Bar { return byDay[name] },
		real(settings.Get("signal_delay_seconds")), Seed(runID))
	if err != nil {
		return nil, err
	}
	found.Set("asset", pyjson.Obj("provider", asset.Get("provider"), "key", asset.Get("key")))
	return found, runs.Keep(runID, File, found)
}
