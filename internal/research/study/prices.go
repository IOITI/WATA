package study

import (
	"context"
	"fmt"

	"github.com/IOITI/wata/internal/history"
)

// kept are the recorded bars of a study, read once however often they are asked: a view asks for the same span the replay
// did.
type kept struct {
	from   *history.Assets
	asked  map[string]history.Recording
	doubts func(error) // told of each that could not be read: a script that asked for it may go on without
}

// open opens the prices an asset of a provider is read from.
func (s *Study) open(provider string) (*kept, error) {
	from, err := history.Open(s.Config, provider, s.Prices, s.Files, s.Log)
	if err != nil {
		return nil, err
	}
	return &kept{from: from, asked: map[string]history.Recording{}, doubts: s.doubts}, nil
}

func (k *kept) Close() { k.from.Close() }

// Bars is what was recorded of an asset from start to end.
func (k *kept) Bars(ctx context.Context, provider, key string, start, end int64) (history.Recording, error) {
	what := fmt.Sprintf("%q %q %d %d", provider, key, start, end)
	if found, is := k.asked[what]; is {
		return found, nil
	}
	found, err := k.from.Bars(ctx, provider, key, start, end)
	if err != nil {
		k.doubts(err)
		return found, err
	}
	k.asked[what] = found
	return found, nil
}
