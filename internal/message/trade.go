package message

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// paris is the zone a trade's message writes its moments in, whatever the trading timezone is.
var paris = pytime.MustZone("Europe/Paris")

// Trade is the message that tells what became of a signal to trade: the signal, then a section for each step made, in
// the order they are added.
type Trade struct {
	log      *slog.Logger
	signal   string // its id
	raised   moment // the alert's own time: how long each step took is counted from it
	sections []string
}

// NewTrade begins the message of a signal, as the web server hands it over. log hears of a time that cannot be read.
func NewTrade(signal *pyjson.Object, log *slog.Logger) *Trade {
	raised := signal.Get("alert_timestamp")
	if !pyjson.Truthy(raised) {
		raised = signal.Get("signal_timestamp")
	}
	t := &Trade{log: log, signal: given(signal, "signal_uuid")}
	t.raised = t.read(raised)
	t.sections = []string{fmt.Sprintf("--- SIGNAL ---\nSignal kind: \"%s\"\nSignal ID: \"%s\"\nSignal timestamp: \"%s\"\n",
		given(signal, "action"), t.signal, t.shown(raised))}
	return t
}

// Turbo is the turbo chosen for a signal, as Saxo describes it. A number is as Saxo wrote it, whole or not, and nil when
// it gave none.
type Turbo struct {
	Description, Symbol, Currency string
	Ask                           any
	AskTime                       string // "" when Saxo does not say when it is from
	CostBuy, CostSell             any
}

// Chosen tells the turbo that was chosen.
func (t *Trade) Chosen(turbo Turbo) {
	cost := func(of any) string {
		if of == nil {
			return "N/A"
		}
		return pytext.Str(of)
	}
	t.section("TURBO SEARCH", fmt.Sprintf(`
Found: %s
Symbol: %s
Price (Ask): %s %s
Price Timestamp: %s
Signal to Ask Time: %s
Est. Cost BUY/SELL: %s/%s
`,
		turbo.Description, turbo.Symbol, pytext.Str(turbo.Ask), turbo.Currency, t.shown(turbo.AskTime), t.since(turbo.AskTime),
		cost(turbo.CostBuy), cost(turbo.CostSell)))
}

// Position is the position a purchase gave, as Saxo describes it: a text, a number as Saxo wrote it, or nil for what it
// left out, which the message says as Python does, None.
type Position struct {
	Instrument, Currency     any
	OpenPrice, Amount, Total any
	OpenedAt                 any
	ID                       any
	Order                    any // the order that bought it
	OrderCost                any
}

// Opened tells the position that was opened.
func (t *Trade) Opened(p Position) {
	currency := pytext.Str(p.Currency)
	t.section("POSITION", fmt.Sprintf(`
✅ Position Opened Successfully
Instrument: %s
Open Price: %s %s
Amount: %s
Total price: %s
Order Cost: %s %s
Time: %s
Total Signal to Exec Time: %s
Position ID: %s
Order ID: %s
Signal ID: %s
`,
		pytext.Str(p.Instrument), pytext.Str(p.OpenPrice), currency, pytext.Str(p.Amount), pytext.Str(p.Total),
		pytext.Str(p.OrderCost), currency, t.shown(p.OpenedAt), t.since(p.OpenedAt), pytext.Str(p.ID), pytext.Str(p.Order), t.signal))
}

// Section adds words of the caller's own under a title.
func (t *Trade) Section(title, words string) { t.section(strings.ToUpper(title), dedent(words)) }

// Values adds values under a title, as JSON.
func (t *Trade) Values(title string, values *pyjson.Object) {
	t.section(strings.ToUpper(title), "```json\n"+string(pyjson.MustMarshal(values, pyjson.Style{Indent: 2}))+"\n```")
}

// Failed tells why nothing was bought: an error, by the name it has in WATA's logs and journal.
func (t *Trade) Failed(name string, err error) { t.failure("ERROR ("+name+")", name, err) }

// PositionNotFound tells an order Saxo accepted whose position was never seen: what is held is not known.
func (t *Trade) PositionNotFound(err error) {
	const name = "PositionNotFoundException"
	t.failure("CRITICAL ERROR ("+name+")", name, err)
}

// NotRecorded tells a trade that was made and could not be written in the database: what was being done there, and of
// what.
func (t *Trade) NotRecorded(err error, operation, entity string) {
	const name = "DatabaseOperationException"
	t.failure("CRITICAL ERROR ("+name+")", name, err, "Operation: "+operation, "Entity ID: "+entity)
}

// Refusal is an order Saxo refused.
type Refusal struct {
	Status int // of its answer, 0 when it gave none
	// Its answer as JSON is read, nil when there is none, with what Saxo calls the refusal and says of it there.
	Answer       any
	Code, Reason string
	Order        *pyjson.Object // the order sent
}

// OrderRefused tells an order that Saxo refused, and why.
func (t *Trade) OrderRefused(err error, r Refusal) {
	const name = "OrderPlacementError"
	status := "Status Code: None"
	if r.Status != 0 {
		status = fmt.Sprintf("Status Code: %d", r.Status)
	}
	t.section("POSITION", dedent(fmt.Sprintf("❌ Error: Order placement failed.\nDetails below.\n%s\nReason: %v", status, err)))

	details := []string{status}
	if pyjson.Truthy(r.Answer) {
		if _, is := r.Answer.(*pyjson.Object); is {
			details = append(details, "Saxo Code: "+or(r.Code, "N/A"), "Saxo Msg: "+or(r.Reason, pytext.Str(r.Answer)))
		} else {
			details = append(details, "Saxo Details: "+pytext.Str(r.Answer))
		}
	}
	if r.Order.Len() > 0 {
		// Without the account's keys: the telegram service keeps this message in its log too.
		details = append(details, "Order Payload: "+string(pyjson.MustMarshal(withoutKeys(r.Order), pyjson.Style{Indent: 2})))
	}
	t.failure("ERROR (Position Processing ("+name+"))", name, err, details...)
}

// String is the message, its sections a blank line apart.
func (t *Trade) String() string { return pytext.Strip(strings.Join(t.sections, "\n\n")) }

func (t *Trade) section(title, body string) {
	t.sections = append(t.sections, "--- "+title+" ---\n"+body)
}

// failure adds an error, with what more is known of it, a line each.
func (t *Trade) failure(title, name string, err error, details ...string) {
	lines := append([]string{fmt.Sprintf("%s: %v", name, err)}, details...)
	t.section(title, dedent(strings.Join(lines, "\n")))
}

// moment is a time a signal or Saxo gives, once read: known is false when there is none, or none that can be read.
type moment struct {
	at    time.Time
	known bool
}

// read reads a time, and says in the log one that cannot be read.
func (t *Trade) read(given any) moment {
	text, _ := given.(string)
	if text == "" {
		return moment{}
	}
	at, _, err := pytime.Parse(strings.ReplaceAll(text, "Z", "+00:00"))
	if err != nil {
		t.log.Warn("Could not parse timestamp: " + text)
		return moment{}
	}
	return moment{at, true}
}

// shown is a time as the message writes it, or as it was given when it cannot be read.
func (t *Trade) shown(given any) string {
	read := t.read(given)
	if text, _ := given.(string); !read.known {
		return or(text, "N/A")
	}
	return read.at.In(paris).Format("2006-01-02 15:04:05 MST")
}

// since is how long after the signal's alert a time is.
func (t *Trade) since(given any) string {
	until := t.read(given)
	if !t.raised.known || !until.known {
		return "N/A"
	}
	seconds := pytime.Seconds(until.at.Sub(t.raised.at))
	switch {
	case seconds < 0:
		return "Invalid (-" + pynum.Fixed(-seconds, 2) + "s)"
	case seconds < 60:
		return pynum.Fixed(seconds, 2) + "s"
	}
	minutes, left := pynum.DivMod(seconds, 60)
	return fmt.Sprintf("%dm %ss", int64(minutes), pynum.Fixed(left, 2))
}

// accountKeys name the account: they are never shown.
var accountKeys = map[string]bool{"AccountKey": true, "ClientKey": true}

// withoutKeys is a value read from JSON without the account's keys, at any depth.
func withoutKeys(value any) any {
	switch v := value.(type) {
	case *pyjson.Object:
		kept := &pyjson.Object{}
		for key, one := range v.All() {
			if !accountKeys[key] {
				kept.Set(key, withoutKeys(one))
			}
		}
		return kept
	case []any:
		kept := make([]any, len(v))
		for i, one := range v {
			kept[i] = withoutKeys(one)
		}
		return kept
	}
	return value
}

// given is what the signal holds under a key, "N/A" when it does not hold it.
func given(signal *pyjson.Object, key string) string {
	if !signal.Has(key) {
		return "N/A"
	}
	return pytext.Str(signal.Get(key))
}

func or(text, otherwise string) string {
	if text == "" {
		return otherwise
	}
	return text
}
