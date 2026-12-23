package study

import (
	"context"

	"github.com/IOITI/wata/internal/history"
)

// kept are the recorded bars of a study, read once however often they are asked: a view asks for the same span the replay
// did.
type kept struct {
	from  *history.Assets
	asked map[asked]history.Recording
}

type asked struct {
	provider, key string
	start, end    int64
}

// open opens the prices an asset of a provider is read from.
func (s *Study) open(provider string) (*kept, error) {
	from, err := history.Open(s.Config, provider, s.Prices, s.Files, s.Log)
	if err != nil {
		return nil, err
	}
	return &kept{from: from, asked: map[asked]history.Recording{}}, nil
}

func (k *kept) Close() { k.from.Close() }

// Bars is what was recorded of an asset from start to end.
func (k *kept) Bars(ctx context.Context, provider, key string, start, end int64) (history.Recording, error) {
	what := asked{provider, key, start, end}
	if found, is := k.asked[what]; is {
		return found, nil
	}
	found, err := k.from.Bars(ctx, provider, key, start, end)
	if err == nil {
		k.asked[what] = found
	}
	return found, err
}
