package feed

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
)

// hushed is the login's, which nothing written may hold.
const hushed = "hush-0123"

// plays makes a feed that talks to the world, and lets the script happen around it.
func (w *world) plays(t *testing.T) *recorder {
	log := slog.New(notedLog{w, ""})
	settings := capital.Settings{
		Enabled: true, Environment: w.Environment, Minutes: w.script.Minutes, DayFiles: w.DayFiles, QuoteFiles: w.QuoteFiles, MonthsKept: w.Months,
		DayFilesKept: w.DaysKept, QuoteFilesKept: w.QuoteDaysKept, AlertAfter: time.Duration(w.AlertAfter) * time.Second, Folder: w.folder,
	}
	for _, one := range w.Instruments {
		settings.Instruments = append(settings.Instruments, capital.Instrument{Epic: one[0], Label: one[1]})
	}
	must := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	for _, act := range w.Before {
		must(w.does(act))
	}
	r := newRecorder(settings, log)
	r.version, r.store, r.market, r.tell, r.stream = "0.115.0", w, w, w.tells, w.stream
	r.scrub = func(text string) string { return strings.ReplaceAll(text, hushed, "***") }
	r.live = newPublisher(w, log)
	if settings.DayFiles {
		r.days = newDayFiles(w.folder, w, log)
	}
	if settings.QuoteFiles {
		r.quotes = newQuoteFiles(w.folder, settings.QuoteFilesKept, log)
	}
	for _, said := range w.Quotes {
		part := strings.Split(said, " ")
		number := func(i int) float64 {
			x, err := strconv.ParseFloat(part[i], 64)
			must(err)
			return x
		}
		w.at(reference.Float(number(0)), func() {
			quote := capital.Quote{Epic: part[1], Bid: number(2), Ask: number(3)}
			if part[4] != "-" {
				quote.Quoted = time.UnixMilli(milliseconds(time.Now()) - int64(number(4)))
			}
			r.take(quote)
		})
	}
	for _, act := range w.Acts {
		w.at(act.At, func() { must(w.does(act)) })
	}
	for _, at := range w.Looks {
		w.at(at, func() { w.note("expects", r.expects()) })
	}
	return r
}

func TestTheFeedRecordsAsPythonDoes(t *testing.T) {
	reference.Each(t, "recorded", func(c struct {
		Script script
		Did    struct {
			Over  string
			Files json.RawMessage
			Notes map[string][]string
		}
	}) (wrong error) {
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(time.Duration(pynum.RoundInt(float64(c.Script.Starts) * 1e9)))
			w := newWorld(c.Script, t.TempDir())
			r := w.plays(t)
			ctx, stop := context.WithCancel(t.Context())
			w.at(c.Script.Lasts, stop)
			publishing, published := context.WithCancel(t.Context())
			go r.live.run(publishing)
			r.run(ctx)
			w.note("store", "ends", r.state().Figures)
			over := pynum.Fixed(w.now().Seconds(), 5)
			files, err := w.files()
			if err != nil {
				t.Error(err)
			}
			published()
			r.close()
			if w.lock != nil {
				_ = w.lock.Close()
			}

			for _, whom := range []string{"log", "store", "rest", "live", "telegram", "expects"} {
				how := c.Script.How
				if len(w.notes[whom]) <= 50 && slices.Contains([]string{"log", "telegram", "expects"}, whom) || how == "briefly" && (whom == "log" || whom == "telegram") {
					how = "whole"
				}
				if wrong = theSame(whom, w.told(whom, how), c.Did.Notes[whom]); wrong != nil {
					wrong = fmt.Errorf("%w\n%s", wrong, strings.Join(w.told(whom, "whole"), "\n"))
					return
				}
			}
			wanted, err := pyjson.Unmarshal(c.Did.Files)
			wrong = cmp.Or(err, theSame("files", linesOf(files), linesOf(wanted.([]any))), theSame("over", []string{over}, []string{c.Did.Over}))
		})
		return wrong
	})
}

func linesOf(files []any) []string {
	lines := make([]string, len(files))
	for i, one := range files {
		lines[i] = string(pyjson.MustMarshal(one, pyjson.Style{}))
	}
	slices.Sort(lines)
	return lines
}

// theSame says what differs first between what was told in Go and in Python.
func theSame(whom string, got, want []string) error {
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i] != want[i] {
			from := max(0, i-1)
			return reference.Different(fmt.Sprint(whom, " ", i, " of ", len(want)), got[min(from, len(got)):min(i+2, len(got))], want[min(from, len(want)):min(i+2, len(want))])
		}
	}
	return nil
}
