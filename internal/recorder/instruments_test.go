package recorder

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
)

// said keeps the lines of the log of what is recorded: their level, the logger, then their words.
type said struct{ lines *[]string }

func (s said) Enabled(context.Context, slog.Level) bool { return true }
func (s said) WithGroup(string) slog.Handler            { return s }
func (s said) WithAttrs([]slog.Attr) slog.Handler       { return s }
func (s said) Handle(_ context.Context, r slog.Record) error {
	level := r.Level.String()
	if r.Level == slog.LevelWarn {
		level = "WARNING"
	}
	*s.lines = append(*s.lines, level+" src.price_recorder.instruments "+r.Message)
	return nil
}

func listening() (*slog.Logger, *[]string) {
	lines := &[]string{}
	return slog.New(said{lines}), lines
}

// failure is how something asked of Saxo failed.
type failure struct {
	Name string `json:"kind"`
	Text string `json:"text"`
}

func (f failure) Kind() string  { return f.Name }
func (f failure) Error() string { return f.Text }

func (f failure) orNil() error {
	if f.Name == "" {
		return nil
	}
	return f
}

// wanted is an instrument as Python wrote it, what it does not say left out.
type wanted struct {
	UIC           int64            `json:"uic"`
	AssetType     string           `json:"asset_type"`
	Role          string           `json:"role"`
	Symbol        *string          `json:"symbol"`
	Description   *string          `json:"description"`
	Currency      *string          `json:"currency"`
	Index         string           `json:"indice"`
	UnderlyingUIC *int64           `json:"underlying_uic"`
	Direction     string           `json:"direction"`
	Barrier       *reference.Float `json:"barrier"`
	Issuer        *string          `json:"issuer"`
}

func (w wanted) instrument() instrument {
	return instrument{
		UIC: w.UIC, AssetType: w.AssetType, Role: w.Role, Symbol: w.Symbol, Description: w.Description, Currency: w.Currency, Index: w.Index,
		UnderlyingUIC: w.UnderlyingUIC, Direction: w.Direction, Barrier: (*float64)(w.Barrier), Issuer: w.Issuer,
	}
}

func instrumentsOf(some []wanted) []instrument {
	all := make([]instrument, len(some))
	for i, one := range some {
		all[i] = one.instrument()
	}
	return all
}

// written says instruments in full, to be compared and read.
func written(some []instrument) string {
	text := ""
	for _, one := range some {
		line, _ := json.Marshal(one)
		text += string(line) + "\n"
	}
	return text
}

// same holds what Go says to what Python said.
func same(asked, got, want string) error {
	if got == want {
		return nil
	}
	return reference.Different(asked, got, want)
}

func objectOf(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	read, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	object, is := read.(*pyjson.Object)
	if !is {
		t.Fatalf("%s is no object", text)
	}
	return object
}

func rowsOf(t *testing.T, text string) []*pyjson.Object {
	t.Helper()
	return objectOf(t, `{"rows": `+text+`}`).Objects("rows")
}

// jsonOf is a value as Python's json.dumps writes it.
func jsonOf(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// knownOf reads what a search listed, by its number.
func knownOf(t *testing.T, text string) finder.Known {
	t.Helper()
	known := finder.Known{}
	for _, pair := range objectOf(t, `{"pairs": `+text+`}`).Get("pairs").([]any) {
		id, _ := pyjson.Whole(pair.([]any)[0])
		row := pair.([]any)[1].(*pyjson.Object)
		name := row.Get("appParsedData").(*pyjson.Object)
		part := func(of string) string { text, _ := name.Get(of).(string); return text }
		known[id] = finder.Listed{Row: row, Name: message.TurboName{
			Index: part("name"), Kind: part("kind"), Direction: part("buysell"), Level: part("price"), Issuer: part("from"),
		}}
	}
	return known
}

type found struct {
	failure

	Rows  string `json:"rows"`
	Known string `json:"known"`
}

// scripted answers each search by a script.
type scripted struct {
	t        *testing.T
	names    []string
	script   map[string]found
	searched [][3]string
}

func (s *scripted) Candidates(_ context.Context, asked finder.Search) (*finder.Candidates, error) {
	name := s.names[len(s.searched)/2]
	s.searched = append(s.searched, [3]string{asked.Exchange, jsonOf(asked.Underlying), string(asked.Direction)})
	told := s.script[name+" "+string(asked.Direction)]
	if err := told.orNil(); err != nil {
		return nil, err
	}
	return &finder.Candidates{Rows: rowsOf(s.t, told.Rows), Known: knownOf(s.t, told.Known)}, nil
}

func TestTurbosAsPython(t *testing.T) {
	type question struct {
		Indices  string           `json:"indices"`
		Script   map[string]found `json:"script"`
		Found    []wanted         `json:"found"`
		Error    string           `json:"error"`
		Searched [][3]string      `json:"searched"`
		Said     []string         `json:"said"`
	}
	reference.Each(t, "turbos", func(c question) error {
		indices := objectOf(t, c.Indices)
		search := &scripted{t: t, names: slices.Collect(indices.Keys()), script: c.Script, searched: [][3]string{}}
		log, lines := listening()
		got, err := turbosNow(t.Context(), search, "CATS_SAXO", indices, log)
		problem := ""
		if err != nil {
			problem = saxo.Kind(err) + ": " + err.Error()
		}
		return same(c.Indices,
			fmt.Sprint(written(got), problem, search.searched, *lines), fmt.Sprint(written(instrumentsOf(c.Found)), c.Error, c.Searched, c.Said))
	})
}

// described answers what Saxo says of an instrument by a script.
type described struct {
	t      *testing.T
	script map[string]found
	asked  []string
}

func (d *described) InstrumentsDetails(_ context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	d.asked = append(d.asked, jsonOf(query))
	told := d.script[query.Get("Uics").(string)]
	if err := told.orNil(); err != nil {
		return nil, err
	}
	return rowsOf(d.t, told.Rows), nil
}

func TestUnderlyingsAsPython(t *testing.T) {
	type question struct {
		Indices string           `json:"indices"`
		Extras  [][3]any         `json:"extras"`
		Script  map[string]found `json:"script"`
		Found   []wanted         `json:"found"`
		Asked   []string         `json:"asked"`
		Said    []string         `json:"said"`
	}
	reference.Each(t, "underlyings", func(c question) error {
		var extras []history.Extra
		for _, one := range c.Extras {
			extras = append(extras, history.Extra{Label: one[0].(string), AssetType: one[1].(string), UIC: int64(one[2].(float64))})
		}
		log, lines := listening()
		saxoSays := &described{t: t, script: c.Script, asked: []string{}}
		got, err := underlyingsOf(t.Context(), saxoSays, saxo.Account{Key: "AbC|dE=="}, objectOf(t, c.Indices), extras, log)
		return same(fmt.Sprint(c.Indices, c.Extras),
			fmt.Sprint(written(got), err, saxoSays.asked, *lines), fmt.Sprint(written(instrumentsOf(c.Found)), error(nil), c.Asked, c.Said))
	}, reference.Renamed{Was: "python -m src.price_recorder.probe", Is: "wataprices probe"})
}

func TestSetsAsPython(t *testing.T) {
	type question struct {
		Most        int      `json:"most"`
		Underlyings []wanted `json:"underlyings"`
		Steps       []struct {
			Day    string   `json:"day"`
			Began  bool     `json:"began"`
			Found  []wanted `json:"found"`
			At     int64    `json:"at"`
			Added  int      `json:"added"`
			Count  int      `json:"count"`
			All    []wanted `json:"all"`
			Fields []string `json:"fields"`
			Wanted [][4]any `json:"wanted"`
			Has    [][3]any `json:"has"`
		} `json:"steps"`
		Said []string `json:"said"`
	}
	reference.Each(t, "sets", func(c question) error {
		log, lines := listening()
		kept := newRecorded(c.Most, instrumentsOf(c.Underlyings), pytime.NewDate(2026, 12, 18))
		for _, step := range c.Steps {
			today, err := time.Parse(time.DateOnly, step.Day)
			if err != nil {
				return err
			}
			began := kept.begins(pytime.DateOf(today))
			added, removed := kept.add(instrumentsOf(step.Found), time.Unix(step.At, 0))
			sayRemoved(log, c.Most, removed)
			var subscriptions [][4]any
			for _, one := range kept.subscriptions(step.Fields) {
				subscriptions = append(subscriptions, [4]any{one.Reference, one.AssetType, one.UICs, one.FieldGroups})
			}
			got := fmt.Sprint(began, added, kept.len(), "\n", written(kept.all()), subscriptions)
			want := fmt.Sprint(step.Began, step.Added, step.Count, "\n", written(instrumentsOf(step.All)), step.Wanted)
			for _, one := range step.Has {
				got += fmt.Sprint(kept.has(key{int64(one[0].(float64)), one[1].(string)}))
				want += fmt.Sprint(one[2])
			}
			if err := same(step.Day, got, want); err != nil {
				return err
			}
		}
		return same("what is said", fmt.Sprint(*lines), fmt.Sprint(c.Said))
	})
}

// change is a total taken to be written, and when it was received.
type change struct {
	of    int64
	total reference.Float
	at    int64
}

func (c *change) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&c.of, &c.total, &c.at})
}

func TestVolumesAsPython(t *testing.T) {
	type question struct {
		Steps []struct {
			Do    string   `json:"do"`
			Of    int64    `json:"of"`
			Row   string   `json:"row"`
			Read  bool     `json:"read"`
			May   []int64  `json:"may"`
			Taken []change `json:"taken"`
		} `json:"steps"`
	}
	reference.Each(t, "volumes", func(c question) error {
		var kept volumes
		var out map[key]traded
		for at, step := range c.Steps {
			may := func(of key) bool { return slices.Contains(step.May, of.uic) }
			switch step.Do {
			case "note":
				total, is := VolumeIn(objectOf(t, step.Row))
				if is != step.Read {
					return reference.Different(step.Row, is, step.Read)
				}
				if is {
					kept.note(key{uic: step.Of}, total, time.Unix(int64(at), 0))
				}
			case "take":
				out = kept.take(may)
				var got []change
				for of, one := range out {
					got = append(got, change{of.uic, reference.Float(one.total), one.at.Unix()})
				}
				slices.SortFunc(got, func(a, b change) int { return cmp.Compare(a.of, b.of) })
				if err := same(fmt.Sprint(at), fmt.Sprint(got), fmt.Sprint(step.Taken)); err != nil {
					return err
				}
			case "give back":
				kept.giveBack(out)
				out = nil
			case "retain":
				kept.retain(may)
			}
		}
		return nil
	})
}
