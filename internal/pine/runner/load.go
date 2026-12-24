package runner

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Load is a script to run on bars, and to hold for the bars that come next.
type Load struct {
	Rule    string // the id it is held under
	Program *pine.Program
	Bars    []bars.Candle
	// Continued says whether each new bar is to continue the run where it stopped, when the script allows it, or to run the
	// script whole: the engine's to say. Nil says nothing of it: no bar will come.
	Continued *bool
	Reads     *pine.Reads // all the runner keeps and answers of the runs; nil for everything
	Detail    bool        // each plot at every bar, and the script's own warnings: a study's
}

// Message is the load as the runner is asked it. bars are its own, or what stands for them.
func (l *Load) Message(bars any) *pyjson.Object {
	p := l.Program
	libraries := make([]*pyjson.Object, len(p.Libraries))
	for i, pin := range p.Libraries {
		libraries[i] = pyjson.Obj("id", pin.ID, "name", pin.Name, "version", pin.Version, "source", p.LibrarySources[i], "sha256", pin.SHA256)
	}
	inputs := &pyjson.Object{}
	for _, input := range p.Inputs {
		inputs.Set(input.ID, input.Value)
	}
	message := pyjson.Obj(
		"op", "load", "rule", l.Rule, "script", pyjson.Obj("source", p.Source, "sha256", p.Script.SHA256), "libraries", libraries,
		"inputs", inputs, "ticker", p.Ticker().String(), "timeframe", p.Timeframe(), "bars", bars,
	)
	if l.Continued != nil {
		message.Set("continued", *l.Continued)
	}
	if l.Reads != nil {
		message.Set("reads", l.Reads.Object())
	}
	if l.Detail {
		message.Set("detail", true)
	}
	return message
}

// inLine is how a message is written. Bars go in one as they are.
var inLine = pyjson.Style{Compact: true, Finite: true, Default: func(value any) (any, error) {
	made, are := value.([]bars.Candle)
	if !are {
		return nil, fmt.Errorf("a %T is nothing a message holds", value)
	}
	return Text(made, true)
}}

// Text is how the runner reads bars, [open time, open, high, low, close, volume, close time] each, with a space after each
// comma unless it is compact.
func Text(made []bars.Candle, compact bool) (pyjson.Raw, error) {
	comma := ", "
	if compact {
		comma = ","
	}
	text := append(make([]byte, 0, 2+len(made)*96), '[')
	for i, bar := range made {
		if i > 0 {
			text = append(text, comma...)
		}
		text = append(strconv.AppendInt(append(text, '['), bar.OpenTime, 10), comma...)
		for _, price := range [...]float64{bar.Open, bar.High, bar.Low, bar.Close} {
			if math.IsNaN(price) || math.IsInf(price, 0) {
				return nil, errors.New("Out of range float values are not JSON compliant")
			}
			text = append(pynum.AppendRepr(text, price), comma...)
		}
		text = append(strconv.AppendInt(text, bar.Volume, 10), comma...)
		text = append(strconv.AppendInt(text, bar.CloseTime, 10), ']')
	}
	return append(text, ']'), nil
}

// Mode is how a script held goes on at the next bar.
type Mode struct {
	Continued bool   // its run is continued
	Whole     string // or why the script is run whole over all its bars
	ForHeap   bool   // for want of room: a larger heap would hold its run
}

func readMode(answer *pyjson.Object) Mode {
	whole, _ := answer.Get("whole").(string)
	return Mode{answer.Get("continued") == true, whole, answer.Get("heap") == true}
}

// Answer is what a script gave of its bars, or of the new ones.
type Answer struct {
	Bars         int64 // that it is held with
	Milliseconds int64 // its run took
	Warnings     []string
	Alerts       []pine.Alert
	Plots        *pyjson.Object // the values of each, by its title, at the bars that raised an alert
	Mode
	Said *pyjson.Object // the whole of it
}

// ReadAnswer reads an answer to a load or to new bars, one that was kept too.
func ReadAnswer(said *pyjson.Object) *Answer {
	a := &Answer{Mode: readMode(said), Said: said}
	a.Bars, _ = pyjson.Whole(said.Get("bars"))
	a.Milliseconds, _ = pyjson.Whole(said.Get("milliseconds"))
	a.Plots, _ = said.Get("plots").(*pyjson.Object)
	a.Warnings = texts(said.Get("warnings"))
	alerts, _ := said.Get("alerts").([]any)
	a.Alerts = make([]pine.Alert, 0, len(alerts))
	for _, one := range alerts {
		if alert, is := one.(*pyjson.Object); is {
			a.Alerts = append(a.Alerts, pine.ReadAlert(alert))
		}
	}
	return a
}

func texts(list any) []string {
	values, _ := list.([]any)
	var found []string
	for _, value := range values {
		if text, is := value.(string); is {
			found = append(found, text)
		}
	}
	return found
}

// Load runs a script on its bars.
func (r *Runner) Load(ctx context.Context, load *Load) (*Answer, error) {
	return r.run(ctx, load.Message(load.Bars))
}

// Append gives a script held the bars that follow its last.
func (r *Runner) Append(ctx context.Context, rule string, made []bars.Candle) (*Answer, error) {
	return r.run(ctx, pyjson.Obj("op", "append", "rule", rule, "bars", made))
}

func (r *Runner) run(ctx context.Context, message *pyjson.Object) (*Answer, error) {
	said, err := r.Request(ctx, message)
	if err != nil {
		return nil, err
	}
	return ReadAnswer(said), nil
}

// Checked is a continued run set beside a whole one over the same bars.
type Checked struct {
	Bars         int64 // the script is held with
	Compared     int64 // those since the last check
	From         *int64
	Same         *bool    // whether the two agreed; nil when nothing was compared
	Differences  []string // the first of them
	Milliseconds int64    // the whole run took
	Mode
}

// Check runs a script whole over all it holds, and sets its continued run beside.
func (r *Runner) Check(ctx context.Context, rule string) (*Checked, error) {
	said, err := r.Request(ctx, pyjson.Obj("op", "check", "rule", rule))
	if err != nil {
		return nil, err
	}
	return ReadChecked(said), nil
}

// ReadChecked reads an answer to a check.
func ReadChecked(said *pyjson.Object) *Checked {
	c := &Checked{Mode: readMode(said), Differences: texts(said.Get("differences"))}
	c.Bars, _ = pyjson.Whole(said.Get("bars"))
	c.Compared, _ = pyjson.Whole(said.Get("compared"))
	c.Milliseconds, _ = pyjson.Whole(said.Get("milliseconds"))
	if from, is := pyjson.Whole(said.Get("from")); is {
		c.From = &from
	}
	if same, is := said.Get("same").(bool); is {
		c.Same = &same
	}
	return c
}

// Unload lets go of a script.
func (r *Runner) Unload(ctx context.Context, rule string) error {
	_, err := r.Request(ctx, pyjson.Obj("op", "unload", "rule", rule))
	return err
}
