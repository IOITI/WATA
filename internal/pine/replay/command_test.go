package replay

import (
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner/runnertest"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// write puts a file in a folder that may not be there yet.
func write(t testing.TB, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o666); err != nil {
		t.Fatal(err)
	}
}

// fetched writes bars as Dukascopy's days are kept, a file for each day of UTC.
func fetched(t testing.TB, prices string, rows bars.Rows) {
	t.Helper()
	days := map[string][][]string{}
	for i, start := range rows.Start {
		at := moment(start)
		line := []string{at, "underlying", "us100", "Dukascopy", "0"}
		for _, side := range []bars.OHLC{rows.Bid.At(i), rows.Ask.At(i)} {
			for _, price := range []float64{side.Open, side.High, side.Low, side.Close} {
				if bars.IsMissing(price) {
					line = append(line, "")
				} else {
					line = append(line, pynum.Repr(price))
				}
			}
		}
		days[at[:10]] = append(days[at[:10]], append(line, strconv.FormatInt(rows.Updates[i], 10)))
	}
	names := strings.Split("ts,role,indice,asset_type,uic,bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,updates", ",")
	for day, lines := range days {
		var packed bytes.Buffer
		zipped := gzip.NewWriter(&packed)
		if err := csv.NewWriter(zipped).WriteAll(append([][]string{names}, lines...)); err != nil {
			t.Fatal(err)
		}
		if err := zipped.Close(); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(prices, "dukascopy", "bars", "us100", day+".csv.gz"), packed.Bytes())
	}
}

func day(t testing.TB, text string) pytime.Date {
	t.Helper()
	if text == "" {
		return pytime.Date{}
	}
	found, err := pytime.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheCommandAnswersAsPythons(t *testing.T) {
	type asked struct {
		Rule, Script      string
		Version           int
		Asset, Side       string
		Bars, Inputs      string
		Map               []string
		Indice            string
		From, To          string
		Messages          bool
		HistoryDays       *int    `json:"history-days"`
		RestartTime       *string `json:"restart-time"`
		Node              string
		Part              json.RawMessage
		Heard, Out, Wrong string
		Code              int
	}
	type question struct {
		Files map[string]string
		Walk  walk
		Asked []asked
	}
	reference.Each(t, "commands", func(c question) error {
		folder := t.TempDir()
		for name, text := range c.Files {
			write(t, filepath.Join(folder, "ta", name), []byte(text))
		}
		fetched(t, filepath.Join(folder, "prices"), c.Walk.rows())
		program, node := filepath.Join(folder, "part"), runnertest.Node(t)
		log := slog.New(slog.DiscardHandler)
		for _, one := range c.Asked {
			write(t, program, one.Part)
			if err := os.Remove(program + ".heard"); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			place := &Place{
				Scripts: pine.NewScripts(filepath.Join(folder, "ta")), Engine: pine.DefaultEngineSettings(), Node: one.Node, Runner: program, Log: log,
				Prices: func(provider string) (*history.Assets, error) {
					return history.Open(nil, provider, filepath.Join(folder, "prices"), "", log)
				},
			}
			if one.Node == "node" {
				place.Node = node
			}
			asked := Asked{
				Rule: one.Rule, Script: one.Script, Version: one.Version, Asset: one.Asset, Side: bars.Side(one.Side), Bars: one.Bars, Inputs: one.Inputs,
				Map: one.Map, Indice: one.Indice, First: day(t, one.From), Last: day(t, one.To), Messages: one.Messages, HistoryDays: one.HistoryDays,
				RestartTime: one.RestartTime,
			}
			var out, wrong bytes.Buffer
			code := asked.Print(t.Context(), func() (*Place, error) { return place, nil }, &out, &wrong)
			said := strings.ReplaceAll(wrong.String(), folder, "<folder>")
			if out.String() != one.Out || said != one.Wrong || code != one.Code {
				return reference.Different(fmt.Sprintf("%+v", asked), fmt.Sprint(code, out.String(), said), fmt.Sprint(one.Code, one.Out, one.Wrong))
			}
			heard, _ := os.ReadFile(program + ".heard")
			if got := digest(heard); len(heard) > 0 && got != one.Heard || len(heard) == 0 && one.Heard != "" {
				return reference.Different(fmt.Sprintf("%+v: heard", asked), got, one.Heard)
			}
		}
		return nil
	})
}

func TestTheCommandSaysWhatKeepsItFromRunning(t *testing.T) {
	var out, wrong bytes.Buffer
	refused := func() (*Place, error) { return nil, errors.New("Config field 'x' must be a text") }
	if code := (Asked{}).Print(t.Context(), refused, &out, &wrong); code != 1 || out.Len() > 0 || wrong.String() != `{"error": "Config field 'x' must be a text"}`+"\n" {
		t.Errorf("%d, %s%s", code, &out, &wrong)
	}
}

func TestADaysMomentsAreUTCs(t *testing.T) {
	if got := moment(time.Date(2026, 10, 25, 1, 0, 0, 0, time.UTC).Unix()); got != "2026-10-25T01:00:00Z" {
		t.Error(got)
	}
}
