package rules

import (
	"errors"
	"fmt"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Source is where an index takes its signals from (trade.config.signal_sources): TradingView's alerts unless the index
// is set to the TA engine, whose live rule then trades it alone. Both feed the web server's store, which keeps the
// newest signal of each index: together, two strategies would close what the other opened.
type Source string

// The two sources, and where they are set.
const (
	TradingView Source = "tradingview"
	Engine      Source = "engine"

	SignalSourcesPath = "trade.config.signal_sources"
)

// Sources are the sources set, by index.
type Sources map[string]Source

// SourcesFrom reads them from the configuration's value: an index absent from them takes TradingView's signals.
func SourcesFrom(value any) Sources {
	set, _ := value.(*pyjson.Object)
	sources := make(Sources, set.Len())
	for index, source := range set.All() {
		if source == string(TradingView) || source == string(Engine) {
			sources[index] = Source(source.(string))
		}
	}
	return sources
}

// Of is the source of an index.
func (s Sources) Of(index string) Source {
	if source, set := s[index]; set {
		return source
	}
	return TradingView
}

// Unattended are the indices set to the engine on which no rule is live, in order: nothing sends them a signal.
func (s Sources) Unattended(live []string) []string {
	var found []string
	for index, source := range s {
		if source == Engine && !slices.Contains(live, index) {
			found = append(found, index)
		}
	}
	slices.Sort(found)
	return found
}

// Unheard are the indices a rule is live on that do not take the engine's signals, in order: the engine sends them
// nothing.
func (s Sources) Unheard(live []string) []string {
	var found []string
	for _, index := range live {
		if s.Of(index) != Engine && !slices.Contains(found, index) {
			found = append(found, index)
		}
	}
	slices.Sort(found)
	return found
}

// CheckSources says why value is no setting of the sources, the allowed indices being given.
func CheckSources(value any, allowed *pyjson.Object) error {
	if value == nil {
		return nil
	}
	set, is := value.(*pyjson.Object)
	if !is {
		return errors.New("must be an object of indices, each with its source (tradingview or engine)")
	}
	for index, source := range set.All() {
		if !allowed.Has(index) {
			return fmt.Errorf("%s is not one of the allowed indices", index)
		}
		if source != string(TradingView) && source != string(Engine) {
			return fmt.Errorf("%s: %s is not a source (tradingview or engine)", index, pytext.ReprOf(source))
		}
	}
	return nil
}
