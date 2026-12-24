package replay

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// question is a folder of scripts and rules, the prices of an asset, and what a command is asked there.
type question[T any] struct {
	Files map[string]string
	Walk  walk
	Asked []T
}

// arguments are those that the replay and the benchmark share, and what the runner says to each and hears.
type arguments struct {
	Rule, Script string
	Version      int
	Asset, Side  string
	Bars, Inputs string
	Map          []string
	Indice       string
	Messages     bool
	HistoryDays  *int    `json:"history-days"`
	RestartTime  *string `json:"restart-time"`
	Node         string
	Part         json.RawMessage
	Heard        string
	Out, Wrong   string
	Code         int
}

func (a *arguments) asked() Asked {
	return Asked{
		Rule: a.Rule, Script: a.Script, Version: a.Version, Asset: a.Asset, Side: bars.Side(a.Side), Bars: a.Bars, Inputs: a.Inputs, Map: a.Map,
		Indice: a.Indice, Messages: a.Messages, HistoryDays: a.HistoryDays, RestartTime: a.RestartTime,
	}
}

type printed func(ctx context.Context, find func() (*Place, error), out, wrong io.Writer) int

// answers asks a command everything that is asked in one folder. The commands are given each question's, and made says what
// its text and what the runner heard are told as.
func answers[T any](t *testing.T, c question[T], command func(one *T) (*arguments, printed), made func(out string, heard []byte) (string, string)) error {
	folder := t.TempDir()
	for name, text := range c.Files {
		write(t, filepath.Join(folder, "ta", name), []byte(text))
	}
	fetched(t, filepath.Join(folder, "prices"), c.Walk.rows())
	program, node := filepath.Join(folder, "part"), runnertest.Node(t)
	log := slog.New(slog.DiscardHandler)
	for i := range c.Asked {
		one, print := command(&c.Asked[i])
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
		var out, wrong bytes.Buffer
		code := print(t.Context(), func() (*Place, error) { return place, nil }, &out, &wrong)
		told, _ := os.ReadFile(program + ".heard")
		answer, heard := made(out.String(), told)
		said, asked := strings.ReplaceAll(wrong.String(), folder, "<folder>"), one.asked()
		if answer != one.Out || said != one.Wrong || code != one.Code {
			return reference.Different(fmt.Sprintf("%+v", asked), fmt.Sprint(code, answer, said), fmt.Sprint(one.Code, one.Out, one.Wrong))
		}
		if len(told) > 0 && heard != one.Heard || len(told) == 0 && one.Heard != "" {
			return reference.Different(fmt.Sprintf("%+v: heard", asked), heard, one.Heard)
		}
	}
	return nil
}

func TestTheCommandAnswersAsPythons(t *testing.T) {
	type asked struct {
		arguments
		From, To string
	}
	reference.Each(t, "commands", func(c question[asked]) error {
		return answers(t, c, func(one *asked) (*arguments, printed) {
			replay := one.asked()
			replay.First, replay.Last = day(t, one.From), day(t, one.To)
			return &one.arguments, replay.Print
		}, func(out string, heard []byte) (string, string) { return out, digest(heard) })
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
