package recordedtest

import "github.com/IOITI/wata/internal/backtest/recorded"

// Walk is an asset made up as a walk (conformance/reference/edges.py): a letter for each ten seconds, how many tenths it
// went from the bar before, "m" for none, or "." when it was not quoted.
type Walk struct {
	Start  int64  `json:"start"`
	Tenths int    `json:"tenths"` // its price before the first bar
	Steps  string `json:"steps"`
}

// Asset are the walk's bars; nil without a walk.
func (w *Walk) Asset() *recorded.Asset {
	if w == nil {
		return nil
	}
	asset, tenths := &recorded.Asset{}, w.Tenths
	for place, step := range []byte(w.Steps) {
		if step == '.' {
			continue
		}
		tenths = max(1, tenths+int(step)-'m')
		asset.Add(w.Start+int64(place)*recorded.Step, float64(tenths)/10)
	}
	return asset
}
