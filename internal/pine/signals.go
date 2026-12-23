package pine

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The two ways a script raises an alert.
const (
	Condition = "alertcondition" // known by its title, which a rule maps to an action
	Call      = "alert"          // without a title: a rule reads all of them, or none
)

// Alert is one that a script raised, read by ReadAlert as the runner answers it.
type Alert struct {
	Type    string
	ID      string  // of the call that raised it: alertcondition_0
	Title   *string // nil when it has none
	Message string
	Time    int64 // when its bar opened, in milliseconds
	// Kept is the alert as it came: a script may hand a number over for its message.
	Kept *pyjson.Object
}

// ReadAlert reads an alert of the runner's answer.
func ReadAlert(object *pyjson.Object) Alert {
	alert := Alert{Kept: object}
	alert.Type, _ = object.Get("type").(string)
	alert.ID, _ = object.Get("id").(string)
	alert.Message, _ = object.Get("message").(string)
	alert.Time, _ = pyjson.Whole(object.Get("time"))
	if title, is := object.Get("title").(string); is {
		alert.Title = &title
	}
	return alert
}

// Key is what makes it one alert of its bar.
func (a Alert) Key() string {
	if a.Type == Condition {
		return Condition + ":" + pytext.Str(a.Kept.Get("title"))
	}
	return Call + ":" + pytext.Str(a.Kept.Get("id")) + ":" + pytext.Str(a.Kept.Get("message"))
}

// Candidate is an alert on its way to a signal.
type Candidate struct {
	Key        string // of its alert
	Title      *string
	Message    string   // the alert's, its placeholders filled in
	Action     Action   // Long, Short or Close; "" when it is no signal, Detail saying why
	Confidence *float64 // from 0 to 2; nil for none
	Detail     string
}

// closeWithEntry is why the close of a bar that raised an entry too is not sent.
const closeWithEntry = "close-position not sent: the same bar raised an entry, which sells the other side first " +
	"(sent after it, the close would sell the position just opened)"

// Settle says which candidates of one bar are sent. One bar makes one trade: when it raises an entry and a close, the close
// is no signal. The trader takes one signal after the other, and an entry sells the positions open before it buys: a close
// adds nothing before it, and would sell the new position after it. An entry the trader refuses leaves the position as it was.
func Settle(ofBar []*Candidate) {
	if !slices.ContainsFunc(ofBar, func(one *Candidate) bool { return one.Action == Long || one.Action == Short }) {
		return
	}
	for _, one := range ofBar {
		if one.Action == Close {
			one.Action, one.Detail = "", closeWithEntry
		}
	}
}

// Interpret is what the rule makes of an alert of its script; nil when it ignores it.
//
// The alert was raised on a closed bar, and the runner answered plots with it: their values by their titles, then by the
// time of a bar. An alert read as a message holds what TradingView's alerts send WATA: an action, the indice, which must be
// the rule's own, and a confidence.
func (r *Rule) Interpret(alert Alert, bar bars.Candle, plots *pyjson.Object, now time.Time) *Candidate {
	action := r.actionOf(alert)
	if action == Ignore {
		return nil
	}
	found := &Candidate{Key: alert.Key(), Title: alert.Title, Action: action}
	found.Message = r.fill(alert.Message, bar, plots, now)
	var notes []string
	if action == Message {
		content, why := r.read(found.Message)
		if why != "" {
			found.Action, found.Detail = "", why
			return found
		}
		text, _ := content.Get("action").(string)
		found.Action = Action(text)
		var note string
		if found.Confidence, note = confidenceOf(content.Get("confidence")); note != "" {
			notes = append(notes, note)
		}
	}
	if found.Confidence == nil && r.ConfidencePlot != "" {
		var note string
		if found.Confidence, note = confidenceOf(plotAt(plots, r.ConfidencePlot, bar)); note != "" {
			notes = append(notes, "the plot "+pytext.Repr(r.ConfidencePlot)+": "+note)
		}
	}
	found.Detail = strings.Join(notes, "; ")
	return found
}

func (r *Rule) actionOf(alert Alert) Action {
	if alert.Type != Condition {
		return cmp.Or(r.AlertCalls, Ignore)
	}
	for _, mapped := range r.Alerts {
		if alert.Title != nil && mapped.Title == *alert.Title {
			return mapped.Action
		}
	}
	return Ignore
}

// read reads the message of an alert as a signal, or says why it is none.
func (r *Rule) read(message string) (content *pyjson.Object, why string) {
	value, err := pyjson.UnmarshalString(message)
	if err != nil {
		return nil, "The message is not JSON"
	}
	content, is := value.(*pyjson.Object)
	if !is {
		return nil, "The message is not a JSON object"
	}
	switch action := content.Get("action"); action {
	case string(Long), string(Short), string(Close):
	default:
		return nil, fmt.Sprintf("The message's action %s is not one WATA sends", pytext.ReprOf(action))
	}
	if indice := content.Get("indice"); indice != nil && indice != r.Indice {
		return nil, fmt.Sprintf("The message is for %s, the rule for %s", pytext.ReprOf(indice), pytext.Repr(r.Indice))
	}
	return content, ""
}

// confidenceOf reads the confidence of an entry, or says why the signal goes without. What gives none says nothing.
func confidenceOf(value any) (confidence *float64, note string) {
	const most = 2 // which the web server takes
	x, is := pyjson.Number(value)
	switch {
	case value == nil:
		return nil, ""
	case !is || math.IsNaN(x) || math.IsInf(x, 0):
		return nil, fmt.Sprintf("a confidence of %s is not a number: sent without", pytext.ReprOf(value))
	case x < 0 || x > most:
		return nil, fmt.Sprintf("a confidence of %s is outside 0 to %d: sent without", pynum.General(x, 6), most)
	}
	return &x, ""
}

// plotAt is the value of a plot at a bar; nil when it has none there.
func plotAt(plots *pyjson.Object, title string, bar bars.Candle) any {
	values, _ := plots.Get(title).(*pyjson.Object)
	return values.Get(strconv.FormatInt(bar.OpenTime, 10))
}

// A placeholder is one run of what is no brace, its blanks taken off after: a script chooses its messages, and must not
// be able to make the reading of one long.
var placeholder = regexp.MustCompile(`\{\{[^{}]+\}\}`)

// fill writes TradingView's placeholders in a message as they are at the close of a bar: {{close}}, {{time}},
// {{plot("Title")}}... One it does not know is left as it is.
func (r *Rule) fill(message string, bar bars.Candle, plots *pyjson.Object, now time.Time) string {
	return placeholder.ReplaceAllStringFunc(message, func(found string) string {
		switch name := pytext.Strip(found[2 : len(found)-2]); name {
		case "open":
			return numberText(bar.Open)
		case "high":
			return numberText(bar.High)
		case "low":
			return numberText(bar.Low)
		case "close":
			return numberText(bar.Close)
		case "volume":
			return numberText(bar.Volume)
		case "time":
			return time.UnixMilli(bar.OpenTime).UTC().Format(pytime.Zulu)
		case "timenow":
			return now.UTC().Format(pytime.Zulu)
		case "ticker":
			return r.Ticker().String()
		case "interval":
			return r.Timeframe()
		default:
			if title, is := plotNamed(name, plots); is {
				return numberText(plotAt(plots, title, bar))
			}
			return found
		}
	})
}

// plotNamed is the title of the plot a placeholder names: by its title, plot("RSI"), or by its place, plot_0 being the
// first one.
func plotNamed(name string, plots *pyjson.Object) (title string, is bool) {
	if inside, is := strings.CutPrefix(name, "plot("); is && strings.HasSuffix(inside, ")") {
		inside = pytext.Strip(strings.TrimSuffix(inside, ")"))
		if len(inside) < 2 || inside[0] != '"' || strings.IndexByte(inside[1:], '"') != len(inside)-2 {
			return "", false
		}
		title = inside[1 : len(inside)-1]
		return title, plots.Has(title)
	}
	place, is := strings.CutPrefix(name, "plot_")
	if !is || !isFigures(place) {
		return "", false
	}
	if n, err := strconv.Atoi(figures(place)); err == nil && n < plots.Len() {
		return slices.Collect(plots.Keys())[n], true
	}
	return "", false
}

// numberText is a value in a message: na for a script is NaN there.
func numberText(value any) string {
	if yes, is := value.(bool); is {
		return strconv.FormatBool(yes)
	}
	if x, is := pyjson.Number(value); !is || math.IsNaN(x) || math.IsInf(x, 0) {
		return "NaN"
	}
	return pytext.Str(value)
}

// Payload is what the web server is sent for a signal raised on a bar that closed at a moment. WATA dates its signals itself,
// whatever a message says, in whole seconds: the web server keeps the latest signal of each indice, and the close of a bar
// is never older than a signal that came before it.
func (r *Rule) Payload(signal *Candidate, closed, now time.Time) *pyjson.Object {
	body := pyjson.Obj("action", string(signal.Action), "indice", r.Indice,
		"signal_timestamp", closed.UTC().Format(pytime.Zulu), "alert_timestamp", now.UTC().Format(pytime.Zulu))
	if signal.Confidence != nil && (signal.Action == Long || signal.Action == Short) {
		body.Set("confidence", *signal.Confidence)
	}
	return body
}
