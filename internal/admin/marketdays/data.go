package marketdays

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	minuteSeconds  = 60
	mostMinuteBars = 4000
	mostPositions  = 20000
)

// Prices reads an index's prices where the pages of the data do: the feed's tables, or the files of the history.
type Prices struct {
	DB      *postgres.DB
	History *providers.History
}

type recorded struct {
	ID          int64
	Epic        string
	Name        *string
	First, Last *int64
}

func (p Prices) capital(ctx context.Context, key string) (*recorded, error) {
	epic, err := providers.CapitalEpic(key)
	if err != nil {
		return nil, err
	}
	found, err := postgres.IfMade(postgres.Rows[recorded](ctx, p.DB, `
		SELECT i.id, i.epic, i.name,
		       extract(epoch FROM first_bar.ts)::bigint AS first_t, extract(epoch FROM last_bar.ts)::bigint AS last_t
		FROM capital_instrument i
		CROSS JOIN LATERAL (SELECT b.ts FROM capital_bar_10s b WHERE b.instrument_id = i.id
		                    ORDER BY b.ts DESC LIMIT 1) last_bar
		CROSS JOIN LATERAL (SELECT b.ts FROM capital_bar_10s b WHERE b.instrument_id = i.id
		                    ORDER BY b.ts LIMIT 1) first_bar
		WHERE i.epic = $1
		ORDER BY last_bar.ts DESC, i.epic`, epic))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// history is a Dukascopy history as it is described, nil for none.
func (p Prices) history(key string) (*pyjson.Object, string, error) {
	label, err := providers.Label(key)
	if err != nil {
		return nil, "", err
	}
	found, err := p.History.Asset(label)
	return found, label, err
}

// absent says whether an error means the index is not there to be read.
func absent(err error) bool {
	return refuse.Is(err, refuse.NotFound) || refuse.Is(err, refuse.NotPossible)
}

// Described is nil for an index nothing is recorded of.
func (p Prices) Described(ctx context.Context, asset Asset) (*Described, error) {
	if asset.Provider == providers.Capital {
		found, err := p.capital(ctx, asset.Key)
		if absent(err) || err == nil && (found == nil || found.First == nil || found.Last == nil) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		description := found.Epic
		if found.Name != nil && *found.Name != "" {
			description = *found.Name
		}
		return &Described{description, *found.First, *found.Last}, nil
	}
	found, _, err := p.history(asset.Key)
	if absent(err) || err == nil && (found.Get("first_t") == nil || found.Get("last_t") == nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	first, _ := pyjson.Number(found.Get("first_t"))
	last, _ := pyjson.Number(found.Get("last_t"))
	return &Described{found.Get("description"), int64(first), int64(last)}, nil
}

// Minutes are the minute bars of a period, at the middle.
func (p Prices) Minutes(ctx context.Context, asset Asset, start, end float64) ([]daykind.Bar, error) {
	seconds := int64(start)
	first := time.Unix(seconds-((seconds%minuteSeconds)+minuteSeconds)%minuteSeconds, 0).UTC()
	last := pytime.FromTimestamp(end, time.UTC)
	var rows bars.Rows
	if asset.Provider == providers.Capital {
		found, err := p.capital(ctx, asset.Key)
		if absent(err) || err == nil && found == nil {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		rows, err = p.DB.CapitalBars(ctx, found.ID, first, last)
		if postgres.NotMade(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	} else {
		found, label, err := p.history(asset.Key)
		if absent(err) || err == nil && found == nil {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if rows, err = p.History.Rows(label, first, last); err != nil {
			return nil, err
		}
	}
	joined, err := bars.Join(rows, minuteSeconds, mostMinuteBars)
	if err != nil {
		return nil, err
	}
	return daykind.MidBars(joined), nil
}

// RulePositions are those opened between two moments from the signals of rules, each with the worst it went to.
func RulePositions(db *postgres.DB) func(context.Context, []string, time.Time, time.Time) ([]*pyjson.Object, error) {
	return func(ctx context.Context, rules []string, from, to time.Time) ([]*pyjson.Object, error) {
		if len(rules) == 0 {
			return nil, nil
		}
		found, err := db.Objects(ctx, fmt.Sprintf(`
			SELECT DISTINCT ON (p.position_id) s.rule_id, p.position_id, p.action, p.position_status,
			       p.execution_time_open, p.execution_time_close,
			       p.position_total_performance_percent, p.position_profit_loss, p.position_close_reason
			FROM ta_signal s JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
			JOIN turbo_data_position p ON p.position_id = j.position_id
			WHERE s.rule_id = ANY($1::text[]) AND p.execution_time_open >= $2 AND p.execution_time_open < $3
			ORDER BY p.position_id ASC, s.raised_at ASC LIMIT %d`, mostPositions), rules, from, to)
		if err != nil || len(found) == 0 {
			return nil, err
		}
		ids := make([]string, len(found))
		for i, position := range found {
			ids[i] = pytext.Str(position.Get("position_id"))
		}
		worst, err := db.Objects(ctx,
			"SELECT position_id, worst_percent FROM position_worst WHERE position_id = ANY($1::text[])", ids)
		if err != nil {
			return nil, err
		}
		of := map[any]any{}
		for _, one := range worst {
			of[one.Get("position_id")] = one.Get("worst_percent")
		}
		for _, position := range found {
			position.Set("position_min_performance_percent", of[position.Get("position_id")])
		}
		slices.SortStableFunc(found, func(a, b *pyjson.Object) int {
			x, _ := a.Get("execution_time_open").(time.Time)
			y, _ := b.Get("execution_time_open").(time.Time)
			return cmp.Or(x.Compare(y), cmp.Compare(pytext.Str(a.Get("position_id")), pytext.Str(b.Get("position_id"))))
		})
		return found, nil
	}
}
