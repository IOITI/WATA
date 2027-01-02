package providers

import (
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
)

var now = time.Unix(1_791_792_000, 0).UTC()

// object reads what Python was given, its moments as PostgreSQL gives them.
func object(t *testing.T, text string) *pyjson.Object {
	read, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	found, _ := read.(*pyjson.Object)
	for key, value := range found.Clone().All() {
		written, is := value.(string)
		if !is || !strings.HasSuffix(key, "_at") {
			continue
		}
		moment, err := time.Parse(time.RFC3339, written)
		if err != nil {
			t.Fatal(err)
		}
		found.Set(key, moment.UTC())
	}
	return found
}

func said(t *testing.T, value any) string {
	text, err := pyjson.Marshal(value, pyjson.Style{Default: func(value any) (any, error) {
		moment, is := value.(time.Time)
		if !is {
			return nil, fmt.Errorf("cannot write %T", value)
		}
		return moment.Format("2006-01-02T15:04:05+00:00"), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestAnAssetIsSaidAsPythonSaysIt(t *testing.T) {
	reference.Each(t, "assets", func(c struct {
		Instrument     string    `json:"instrument"`
		Refresh        int       `json:"refresh"`
		Saxo           string    `json:"saxo"`
		SaxoStatus     string    `json:"saxo_status"`
		Row            string    `json:"row"`
		Capital        string    `json:"capital"`
		State          string    `json:"state"`
		CapitalStatus  string    `json:"capital_status"`
		Provider       [2]string `json:"provider"`
		Enabled        bool      `json:"enabled"`
		Running        bool      `json:"running"`
		Recorder       [2]string `json:"recorder"`
		HistoryEnabled bool      `json:"history_enabled"`
		Fetch          string    `json:"fetch"`
		Keep           string    `json:"keep"`
		History        [2]string `json:"history"`
	}) error {
		instrument := object(t, c.Instrument)
		if got := said(t, SaxoAsset(instrument)); got != c.Saxo {
			return reference.Different(c.Instrument, got, c.Saxo)
		}
		if got := SaxoStatus(instrument, now, time.Duration(c.Refresh)*time.Second); got != c.SaxoStatus {
			return reference.Different(c.Instrument, got, c.SaxoStatus)
		}
		asset := CapitalAsset(object(t, c.Row))
		if got := said(t, asset); got != c.Capital {
			return reference.Different(c.Row, got, c.Capital)
		}
		var state *health.Sign
		if c.State != "" {
			read := object(t, c.State)
			state = &health.Sign{}
			state.At, _ = read.Get("updated_at").(time.Time)
			state.State, _ = read.Get("state").(string)
			state.Detail, _ = read.Get("detail").(string)
			state.Figures, _ = read.Get("figures").(*pyjson.Object)
		}
		if got := CapitalStatus(asset, state, now); got != c.CapitalStatus {
			return reference.Different(c.State, got, c.CapitalStatus)
		}
		status, detail := health.FeedState(c.Enabled, state, now)
		if got := [2]string{string(status), detail}; got != c.Provider {
			return reference.Different(c.State, got, c.Provider)
		}
		status, detail = RecorderState(c.Enabled, health.OK, "Recording 3 instruments", c.Running)
		if got := [2]string{string(status), detail}; got != c.Recorder {
			return reference.Different("recorder", got, c.Recorder)
		}
		status, detail = HistoryState(c.HistoryEnabled, object(t, c.Fetch), object(t, c.Keep))
		if got := [2]string{string(status), reference.Uncounted(detail)}; got != c.History {
			return reference.Different(c.Fetch+c.Keep, got, c.History)
		}
		return nil
	})
}

func TestAKeyIsCheckedBeforeAnythingIsBuiltFromIt(t *testing.T) {
	reference.Each(t, "keys", func(c struct {
		Key        string `json:"key"`
		Saxo       string `json:"saxo"`
		SaxoOK     bool   `json:"saxo_ok"`
		Capital    string `json:"capital"`
		CapitalOK  bool   `json:"capital_ok"`
		Label      string `json:"label"`
		LabelOK    bool   `json:"label_ok"`
		Provider   string `json:"provider"`
		ProviderOK bool   `json:"provider_ok"`
	}) error {
		id, err := SaxoID(c.Key)
		for _, one := range []struct {
			got  any
			err  error
			want string
			ok   bool
		}{
			{id, err, c.Saxo, c.SaxoOK},
			{first(CapitalEpic(c.Key)), second(CapitalEpic(c.Key)), c.Capital, c.CapitalOK},
			{first(Label(c.Key)), second(Label(c.Key)), c.Label, c.LabelOK},
			{first(Checked(c.Key)), second(Checked(c.Key)), c.Provider, c.ProviderOK},
		} {
			got := fmt.Sprint(one.got)
			if one.err != nil {
				got = one.err.Error()
			}
			if got != one.want || (one.err == nil) != one.ok {
				return reference.Different(c.Key, got, one.want)
			}
		}
		return nil
	})
}

func first(value string, _ error) string { return value }
func second(_ string, err error) error   { return err }

func TestWhatWasFetchedIsKeptAndSaidAsPythonDoes(t *testing.T) {
	reference.Each(t, "history", func(c struct {
		Files map[string]string `json:"files"`
		Steps []struct {
			Op       string `json:"op"`
			Label    string `json:"label"`
			Symbol   string `json:"symbol"`
			Want     string `json:"want"`
			Error    string `json:"error"`
			Status   int    `json:"status"`
			Registry string `json:"registry"`
		} `json:"steps"`
	}) error {
		root := t.TempDir()
		for name, text := range c.Files {
			path := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			content := []byte(text)
			if strings.HasSuffix(name, suffix) {
				var packed strings.Builder
				zipped := gzip.NewWriter(&packed)
				_, _ = zipped.Write(content)
				_ = zipped.Close()
				content = []byte(packed.String())
			}
			if err := os.WriteFile(path, content, 0o600); err != nil {
				return err
			}
		}
		h := NewHistory(root)
		for i, step := range c.Steps {
			var got string
			var err error
			switch step.Op {
			case "instruments":
				got = said(t, h.Instruments())
			case "offered":
				got = said(t, h.Offered())
			case "add":
				var added *pyjson.Object
				if added, err = h.Add(step.Symbol, step.Label); err == nil {
					got = said(t, added)
				}
			case "remove":
				err = h.Remove(step.Label)
			case "labels":
				listed := []any{}
				for _, label := range h.Labels() {
					days := []any{}
					for _, day := range h.Days(label) {
						days = append(days, day.String())
					}
					listed = append(listed, []any{label, days})
				}
				got = said(t, listed)
			case "symbol":
				got = "null"
				if symbol, is := h.SymbolOf(step.Label); is {
					got = said(t, symbol)
				}
			case "asset":
				var asset *pyjson.Object
				asset, err = h.Asset(step.Label)
				got = said(t, asset)
			case "rows":
				var rows bars.Rows
				rows, err = h.Rows(step.Label, time.Date(2026, 10, 3, 5, 0, 0, 0, time.UTC), time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC))
				got = written(rows)
			}
			status, message := 0, ""
			var refused *refuse.Error
			switch {
			case errors.As(err, &refused):
				status, message = map[refuse.Kind]int{refuse.Invalid: 422, refuse.NotFound: 404}[refused.Kind], refused.Error()
			case err != nil:
				return err
			}
			asked := fmt.Sprintf("step %d: %s %s %s of %v", i, step.Op, step.Label, step.Symbol, c.Files)
			if status != step.Status || message != step.Error {
				return reference.Different(asked, fmt.Sprint(status, message), fmt.Sprint(step.Status, step.Error))
			}
			if err == nil && got != step.Want {
				return reference.Different(asked, got, step.Want)
			}
			registry, _ := os.ReadFile(h.registry())
			if string(registry) != step.Registry {
				return reference.Different(asked, string(registry), step.Registry)
			}
		}
		return nil
	})
}

func written(rows bars.Rows) string {
	lines := make([]string, rows.Len())
	for i := range lines {
		words := []string{fmt.Sprint(rows.Start[i])}
		for _, price := range slices.Concat(prices(rows.Bid.At(i)), prices(rows.Ask.At(i))) {
			if bars.IsMissing(price) {
				words = append(words, "-")
				continue
			}
			words = append(words, pynum.Repr(price))
		}
		lines[i] = strings.Join(append(words, fmt.Sprint(rows.Updates[i])), " ")
	}
	return strings.Join(lines, ";")
}

func prices(one bars.OHLC) []float64 { return []float64{one.Open, one.High, one.Low, one.Close} }
