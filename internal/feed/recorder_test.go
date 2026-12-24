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

	"github.com/IOITI/wata/internal/bars"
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

// A disk that does not answer costs no bar and delays none: they are in the database, the last ones too, before the feed
// gives up on its quotes.
func TestAWriteOfQuotesThatHangsDelaysNoBar(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(script{
			Environment: capital.Demo, Instruments: [][2]string{{"US100", "us100"}}, QuoteFiles: true, AlertAfter: 300,
			Quotes: []string{"1 US100 100.0 101.0 -", "22 US100 102.0 103.0 -"}, Statuses: map[string][]string{"US100": {"-1 TRADEABLE"}},
		}, t.TempDir())
		r := w.plays(t)
		r.quotes.turn <- struct{}{} // a write is under way, and never ends
		ctx, stop := context.WithTimeout(t.Context(), 25*time.Second)
		defer stop()
		r.run(ctx)
		over := w.now()

		var bars []string
		for _, one := range w.notes["store"] {
			if strings.HasPrefix(one.what, `["bars"`) {
				bars = append(bars, fmt.Sprint(one.at.Milliseconds(), " ", one.what))
			}
		}
		want := []string{
			`10010 ["bars", 0, true, 1, [[1, 100.0, 100.0, 100.0, 100.0, 101.0, 101.0, 101.0, 101.0, 1, 0]]]`,
			`20010 ["bars", 10, true, 1, [[1, 100.0, 100.0, 100.0, 100.0, 101.0, 101.0, 101.0, 101.0, 0, 0]]]`,
			`25000 ["bars", 20, true, 1, [[1, 100.0, 102.0, 100.0, 102.0, 101.0, 103.0, 101.0, 103.0, 1, 0]]]`,
		}
		if !slices.Equal(bars, want) {
			t.Errorf("bars written:\n%s", strings.Join(bars, "\n"))
		}
		said := w.told("log", "whole")
		if last := said[len(said)-1]; !strings.HasSuffix(last, `"At the stop, 2 quote line(s) could not be written (a write was still under way)."]`) || over < 26*time.Second || over > 26*time.Second+10*time.Millisecond {
			t.Errorf("after %s: %s", over, last)
		}
		<-r.quotes.turn
		r.close()
	})
}

// As the feed stops, the database has eight seconds to take the last bars, and no more.
func TestADatabaseThatHangsAtTheStopIsNotWaitedForLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(script{
			Environment: capital.Demo, Instruments: [][2]string{{"US100", "us100"}}, AlertAfter: 300, Quotes: []string{"1 US100 100.0 101.0 -"},
			Faults: []failure{{Whom: "store", From: 5, Until: 1000, Takes: 1000}}, Statuses: map[string][]string{"US100": {"-1 TRADEABLE"}},
		}, t.TempDir())
		r := w.plays(t)
		ctx, stop := context.WithTimeout(t.Context(), 7*time.Second)
		defer stop()
		r.run(ctx)
		r.close()
		said := w.told("log", "whole")
		if last := said[len(said)-1]; w.now() != 7*time.Second+databaseWithin || !strings.HasSuffix(last, `"The last bars could not be written: "]`) {
			t.Errorf("after %s: %s", w.now(), last)
		}
	})
}

func TestAQuoteIsInTheSameTenSecondsInItsFileAsInItsBar(t *testing.T) {
	const ten = bars.Seconds * time.Second
	for _, after := range []time.Duration{0, 1, 100 * time.Microsecond, ten - 100*time.Microsecond, ten - time.Microsecond, ten - 10, ten - 1, ten} {
		synctest.Test(t, func(t *testing.T) {
			r := newRecorder(capital.Settings{Instruments: []capital.Instrument{{Epic: "US100", Label: "us100"}}}, slog.New(slog.DiscardHandler))
			r.live, r.quotes = newPublisher(nil, r.log), newQuoteFiles(t.TempDir(), 0, r.log)
			time.Sleep(after)
			r.take(capital.Quote{Epic: "US100", Bid: 1, Ask: 2})
			rx, _, _ := strings.Cut(string(r.quotes.taken()[0].lines), ",")
			sent, err := strconv.ParseInt(rx, 10, 64)
			if begins := r.followed["US100"].forming.bar.Start; err != nil || sent/10_000*10 != begins || begins != 946_684_800+int64(after/ten)*10 {
				t.Errorf("received %v after the start of ten seconds: %s in the files, in the bar of %d (%v)", after, rx, begins, err)
			}
		})
	}
}
