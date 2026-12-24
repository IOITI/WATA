package shadow

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
)

// The report: for each role, what was compared, how much is the same, and each difference in a line. It prints no key, no
// amount of money and no number of turbos, which would say what the account holds.

// Records is what the report reads.
type Records interface {
	ShadowUsages(ctx context.Context, from, to time.Time) ([]postgres.ShadowUsage, error)
	ShadowNotes(ctx context.Context, from, to time.Time) (said, refused []postgres.ShadowCount, err error)
	JournalOf(ctx context.Context, schema string, from, to time.Time) ([]postgres.Journaled, error)
	RequestsOf(ctx context.Context, schema string, from, to time.Time) ([]postgres.Asked, error)
	ShadowSawIn(ctx context.Context, from, to time.Time) ([]postgres.Seen, error)
	ShadowPriceBars(ctx context.Context, schema string, from, to time.Time) ([]postgres.RecorderBar, error)
	ShadowPriceTimes(ctx context.Context, schema string, from, to time.Time) ([]time.Time, error)
	ShadowComparedIn(ctx context.Context, role string, from, to time.Time) ([]postgres.Verdict, error)
	RaisedOf(ctx context.Context, schema string, from, to time.Time) ([]postgres.Raised, error)
}

// Comparison is what the report says of one role.
type Comparison struct {
	Compared, Same int
	Asked          int // live sales asked over the queue, which the shadow does not decide
	Differences    []Difference
	Not            map[string]int // what could not be compared, by why
	Times          []string       // how long things took, each side
}

// Difference is one thing the two do not say alike.
type Difference struct {
	At                 time.Time
	What, Live, Shadow string
}

func (c *Comparison) same() { c.Compared, c.Same = c.Compared+1, c.Same+1 }

func (c *Comparison) differ(at time.Time, what, live, shadow string) {
	c.Compared++
	c.Differences = append(c.Differences, Difference{at, what, printable(live), printable(shadow)})
}

func (c *Comparison) not(why string) {
	if c.Not == nil {
		c.Not = map[string]int{}
	}
	c.Not[why]++
}

var (
	ofTheAccount = regexp.MustCompile(`(?i)balance|account|cash|fund|spending|value|eur|€|accountkey|clientkey`)
	figures      = regexp.MustCompile(`[-+]?\d+(?:[.,]\d+)*`)
	secrets      = &logging.Secrets{}
)

// longest is as much of a reason as a line holds.
const longest = 160

func printable(text string) string {
	text = secrets.Redact(text)
	if ofTheAccount.MatchString(text) {
		text = figures.ReplaceAllString(text, "#")
	}
	if len(text) > longest {
		text = strings.ToValidUTF8(text[:longest], "") + "…"
	}
	return text
}

// ran says whether the shadow was running at a moment, with what a run of a role noted of itself.
func ran(usage []postgres.ShadowUsage, role string, at time.Time) bool {
	return slices.ContainsFunc(usage, func(u postgres.ShadowUsage) bool {
		return u.Role == role && !at.Before(u.StartedAt.Add(settling)) && !at.After(u.SeenAt)
	})
}

// settling is how long after its start a shadow is not held to anything: it is still reading what stands.
const settling = 30 * time.Second

const notRunning = "the shadow was not running then"

// orders gives, of the requests of a journal's line, the first purchase and the positions sold.
func orders(requests []postgres.Asked, line postgres.Journaled) (bought *postgres.Asked, sold []string) {
	for i, r := range requests {
		switch {
		case r.By != "trader":
		case r.Purpose == "open" && r.SignalUUID == line.UUID:
			if bought == nil {
				bought = &requests[i]
			}
		case r.Purpose == "close" && r.PositionID != "" && !r.At.Before(line.ReceivedAt) && !r.At.After(line.DecidedAt):
			sold = append(sold, r.PositionID)
		}
	}
	slices.Sort(sold)
	return bought, slices.Compact(sold)
}

// The orders are the same when they spend alike: the quote of a moment later takes a turbo more or less.

// samePrice says whether two prices read a moment apart are the same quote or the next.
func samePrice(a, b float64) bool { return math.Abs(a-b) <= 0.005*math.Max(a, b)+0.005 }

// CompareTrader sets what the shadow decided of each signal beside what the live trader did of it.
func CompareTrader(live, shadow []postgres.Journaled, liveAsked, shadowAsked []postgres.Asked, usage []postgres.ShadowUsage) Comparison {
	var c Comparison
	mine := map[string]postgres.Journaled{}
	for _, line := range shadow {
		mine[line.UUID] = line
	}
	var took, mineTook []time.Duration
	for _, one := range live {
		other, is := mine[one.UUID]
		delete(mine, one.UUID)
		signal := one.Action + " " + one.UUID
		switch {
		case !ran(usage, Trader.Name, one.ReceivedAt):
			c.not(notRunning)
			continue
		case !is:
			c.differ(one.ReceivedAt, signal, one.Outcome+": "+one.Reason, "no line in its journal")
			continue
		}
		bought, sold := orders(liveAsked, one)
		would, wouldSell := orders(shadowAsked, other)
		if one.Outcome == "closed" && strings.Contains(other.Reason, "No open position") {
			c.not("the live trader had sold before the shadow looked")
			continue
		}
		switch {
		case bought != nil && would != nil:
			var apart []string
			if bought.UIC != would.UIC {
				apart = append(apart, fmt.Sprintf("another turbo (%d, %d)", bought.UIC, would.UIC))
			}
			if !samePrice(bought.Price, would.Price) {
				apart = append(apart, fmt.Sprintf("another ask (%g, %g)", bought.Price, would.Price))
			} else if math.Abs(bought.Amount*bought.Price-would.Amount*would.Price) > 1.5*math.Max(bought.Price, would.Price) {
				apart = append(apart, fmt.Sprintf("another amount at the same ask (%+.0f %% in the shadow)", 100*(would.Amount/bought.Amount-1)))
			}
			if !slices.Equal(sold, wouldSell) {
				apart = append(apart, "other positions sold first")
			}
			if len(apart) > 0 {
				c.differ(one.ReceivedAt, signal, "bought", strings.Join(apart, ", "))
			} else {
				c.same()
			}
			took, mineTook = append(took, bought.At.Sub(one.ReceivedAt)), append(mineTook, would.At.Sub(other.ReceivedAt))
		case bought != nil:
			c.differ(one.ReceivedAt, signal, "bought", other.Outcome+": "+other.Reason)
		case would != nil:
			c.differ(one.ReceivedAt, signal, one.Outcome+": "+one.Reason, "would have bought")
		case one.Outcome != other.Outcome || one.Reason != other.Reason:
			c.differ(one.ReceivedAt, signal, one.Outcome+": "+one.Reason, other.Outcome+": "+other.Reason)
		case !slices.Equal(sold, wouldSell):
			c.differ(one.ReceivedAt, signal, fmt.Sprintf("sold %v", sold), fmt.Sprintf("would sell %v", wouldSell))
		default:
			c.same()
		}
	}
	for _, other := range slices.SortedFunc(maps.Values(mine), func(a, b postgres.Journaled) int { return a.ReceivedAt.Compare(b.ReceivedAt) }) {
		if ran(usage, Trader.Name, other.ReceivedAt) {
			c.differ(other.ReceivedAt, other.Action+" "+other.UUID, "no line in its journal", other.Outcome+": "+other.Reason)
		}
	}
	if len(took) > 0 {
		c.Times = append(c.Times, fmt.Sprintf("signal received to order: live %s, shadow %s (median, slowest tenth)", spread(took), spread(mineTook)))
	}
	return c
}

func spread(all []time.Duration) string {
	slices.Sort(all)
	at := func(share float64) time.Duration { return all[int(share*float64(len(all)-1)+0.5)] }
	return fmt.Sprintf("%.2f s, %.2f s", at(0.5).Seconds(), at(0.9).Seconds())
}

// monitorSales are the first sale the monitor asked for each position.
func monitorSales(asked []postgres.Asked) map[string]postgres.Asked {
	first := map[string]postgres.Asked{}
	for _, r := range asked {
		if r.By == "position_monitor" && r.Purpose == "close" && r.PositionID != "" {
			if _, known := first[r.PositionID]; !known {
				first[r.PositionID] = r
			}
		}
	}
	return first
}

// together is how far apart two monitors may decide the same sale: each looks once a second, at its own stream.
const together = 10 * time.Second

// asked says whether a sale of the live monitor was asked of it over the queue, by the console or by the trader's
// hand-over, and not decided: its reason is then the asker's, which begins as an explicit close's.
func asked(sale postgres.Asked) bool {
	return sale.By == "position_monitor" && strings.HasPrefix(sale.Reason, "Explicit Close")
}

// neverSaw says whether the shadow's own records show that it watched a position and never had the quote a live sale
// was decided on: the sale, at work, took the position off its stream first. A sale decided on the index's estimate has
// no quote of its own, and is compared.
func neverSaw(saw []postgres.Seen, sale postgres.Asked) bool {
	if sale.Outcome != "accepted" || sale.Price <= 0 || strings.Contains(sale.Reason, "between quotes") {
		return false
	}
	watched := false
	for _, q := range saw {
		if q.PositionID != sale.PositionID {
			continue
		}
		watched = true
		if math.Abs(q.Bid-sale.Price) < 1e-9 && q.At.After(sale.At.Add(-time.Minute)) && q.At.Before(sale.At.Add(together)) {
			return false
		}
	}
	return watched
}

// CompareMonitor sets the sales the shadow decided beside those of the live position monitor.
func CompareMonitor(liveAsked, shadowAsked []postgres.Asked, saw []postgres.Seen, usage []postgres.ShadowUsage) Comparison {
	var c Comparison
	live, mine := monitorSales(liveAsked), monitorSales(shadowAsked)
	all := map[string]time.Time{}
	for id, r := range mine {
		all[id] = r.At
	}
	for id, r := range live {
		all[id] = r.At
	}
	for _, id := range slices.SortedFunc(maps.Keys(all), func(a, b string) int { return cmp.Or(all[a].Compare(all[b]), strings.Compare(a, b)) }) {
		one, sold := live[id]
		other, would := mine[id]
		what := "position " + id
		switch {
		case !ran(usage, Monitor.Name, all[id]):
			c.not(notRunning)
		case sold && asked(one):
			c.Asked++
		case sold && !would && neverSaw(saw, one):
			c.not("the live sale took the position away before the shadow had the quote that decided it")
		case sold && !would:
			c.differ(one.At, what, "sold: "+one.Reason, "not sold")
		case would && !sold:
			c.differ(other.At, what, "not sold", "would sell: "+other.Reason)
		case figures.ReplaceAllString(one.Reason, "#") != figures.ReplaceAllString(other.Reason, "#"):
			c.differ(one.At, what, one.Reason, other.Reason)
		case other.At.Sub(one.At).Abs() > together:
			c.differ(one.At, what, "sold at "+one.At.UTC().Format("15:04:05"), "at "+other.At.UTC().Format("15:04:05"))
		case !samePrice(one.Price, other.Price):
			c.differ(one.At, what, fmt.Sprintf("on a bid of %g", one.Price), fmt.Sprintf("on %g", other.Price))
		default:
			c.same()
		}
	}
	return c
}

// handed says what an engine did of a signal, what the web server answered aside: a shadow's goes nowhere.
func handed(outcome string) string {
	if outcome == "failed" {
		return "sent"
	}
	return outcome
}

// CompareEngine sets the signals the shadow raised beside the live engine's, bar for bar.
func CompareEngine(live, shadow []postgres.Raised, usage []postgres.ShadowUsage) Comparison {
	var c Comparison
	type key struct {
		rule, alert string
		bar         int64
	}
	of := func(r postgres.Raised) key { return key{r.Rule, r.Key, r.Bar.UnixNano()} }
	mine := map[key]postgres.Raised{}
	for _, r := range shadow {
		mine[of(r)] = r
	}
	said := func(r postgres.Raised) string {
		line := fmt.Sprintf("%s (%s, %s", r.Action, r.Mode, handed(r.Outcome))
		if r.Confidence >= 0 { // -1 where the script says none
			line += fmt.Sprintf(", confidence %g", r.Confidence)
		}
		return line + ")"
	}
	var took, mineTook []time.Duration
	for _, one := range live {
		other, is := mine[of(one)]
		delete(mine, of(one))
		what := fmt.Sprintf("%s, %s on the bar of %s", one.Name, one.Key, one.Bar.UTC().Format("15:04:05"))
		switch {
		case !ran(usage, Engine.Name, one.BarClosedAt):
			c.not(notRunning)
		case !is:
			c.differ(one.BarClosedAt, what, said(one), "not raised")
		case said(one) != said(other):
			c.differ(one.BarClosedAt, what, said(one), said(other))
		default:
			c.same()
			took, mineTook = append(took, one.RaisedAt.Sub(one.BarClosedAt)), append(mineTook, other.RaisedAt.Sub(other.BarClosedAt))
		}
	}
	for _, other := range slices.SortedFunc(maps.Values(mine), func(a, b postgres.Raised) int {
		return cmp.Or(a.Bar.Compare(b.Bar), strings.Compare(a.Rule+a.Key, b.Rule+b.Key))
	}) {
		if ran(usage, Engine.Name, other.BarClosedAt) {
			what := fmt.Sprintf("%s, %s on the bar of %s", other.Name, other.Key, other.Bar.UTC().Format("15:04:05"))
			c.differ(other.BarClosedAt, what, "not raised", said(other))
		}
	}
	if len(took) > 0 {
		c.Times = append(c.Times, fmt.Sprintf("bar closed to signal raised: live %s, shadow %s (median, slowest tenth)", spread(took), spread(mineTook)))
	}
	return c
}

// fromVerdicts gathers what a shadow compared as it ran.
func fromVerdicts(verdicts []postgres.Verdict) Comparison {
	var c Comparison
	for _, v := range verdicts {
		switch {
		case v.Not != "":
			c.not(v.Not)
		case v.Same:
			c.same()
		default:
			c.differ(v.At, v.What, v.Live, v.Shadow)
		}
	}
	return c
}

// mostLines is how many differences of a role are printed.
const mostLines = 30

// Write prints one role's part.
func (c Comparison) Write(out io.Writer) {
	fmt.Fprintf(out, "  compared %d, the same %d, different %d\n", c.Compared, c.Same, len(c.Differences))
	for i, d := range c.Differences {
		if i == mostLines {
			fmt.Fprintf(out, "  … and %d more\n", len(c.Differences)-mostLines)
			break
		}
		fmt.Fprintf(out, "  %s %s\n      live:   %s\n      shadow: %s\n", d.At.UTC().Format("15:04:05"), d.What, d.Live, d.Shadow)
	}
	for _, why := range slices.Sorted(maps.Keys(c.Not)) {
		fmt.Fprintf(out, "  not compared, %d: %s\n", c.Not[why], why)
	}
	if c.Asked > 0 {
		fmt.Fprintf(out, "  asked, not decided: %d (sales the console or the trader asked over the queue)\n", c.Asked)
	}
	for _, line := range c.Times {
		fmt.Fprintf(out, "  %s\n", line)
	}
}

// Roles are those the report knows, in its order.
var Roles = []Role{Trader, Monitor, Engine, Web, Watchlist, Recorder, Scheduler, Control}

// Report prints the day, a day of UTC, of one role or of all.
func Report(ctx context.Context, out io.Writer, records Records, day time.Time, only string) error {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	usage, err := records.ShadowUsages(ctx, from, to)
	if err != nil {
		return err
	}
	said, refused, err := records.ShadowNotes(ctx, from, to)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "wata-shadow, %s (UTC)\n", from.Format(time.DateOnly))
	found := false
	for _, role := range Roles {
		if only != "" && only != role.Name {
			continue
		}
		found = true
		fmt.Fprintf(out, "\n%s\n", role.Name)
		var runs []postgres.ShadowUsage
		for _, u := range usage {
			if u.Role == role.Name {
				runs = append(runs, u)
			}
		}
		if len(runs) == 0 {
			fmt.Fprintln(out, "  the shadow did not run: nothing is compared")
			continue
		}
		c, err := compare(ctx, records, role, from, to, usage)
		if err != nil {
			return err
		}
		c.Write(out)
		var requests, waited, denied, rss int64
		var cpu float64
		for _, u := range runs {
			requests, waited, denied, rss, cpu = requests+u.Requests, waited+u.WaitedMS, denied+u.Refused, max(rss, u.RSS), cpu+u.CPU
		}
		fmt.Fprintf(out, "  used: %d starts, %d requests to Saxo (%.1f s waited, %d refused before leaving), %d MB at most, %.0f s of processor\n",
			len(runs), requests, float64(waited)/1000, denied, rss/1024, cpu)
		for _, n := range said {
			if n.Role == role.Name {
				fmt.Fprintf(out, "  kept unsaid or unsent: %d %s\n", n.Times, n.What)
			}
		}
		for _, n := range refused {
			if n.Role == role.Name {
				fmt.Fprintf(out, "  refused by the database: %d %s\n", n.Times, n.What)
			}
		}
	}
	if !found {
		return fmt.Errorf("no role %q is compared", only)
	}
	return nil
}

func compare(ctx context.Context, records Records, role Role, from, to time.Time, usage []postgres.ShadowUsage) (Comparison, error) {
	if role.live {
		verdicts, err := records.ShadowComparedIn(ctx, role.Name, from, to)
		if err != nil {
			return Comparison{}, err
		}
		return fromVerdicts(verdicts), nil
	}
	if role.Name == Recorder.Name {
		return comparePrices(ctx, records, role, from, to)
	}
	if role.Name == Engine.Name {
		live, err := records.RaisedOf(ctx, "public", from, to)
		if err != nil {
			return Comparison{}, err
		}
		mine, err := records.RaisedOf(ctx, role.Schema(), from, to)
		if err != nil {
			return Comparison{}, err
		}
		return CompareEngine(live, mine, usage), nil
	}
	liveAsked, err := records.RequestsOf(ctx, "public", from, to)
	if err != nil {
		return Comparison{}, err
	}
	shadowAsked, err := records.RequestsOf(ctx, role.Schema(), from, to)
	if err != nil {
		return Comparison{}, err
	}
	if role.Name == Monitor.Name {
		saw, err := records.ShadowSawIn(ctx, from, to)
		if err != nil {
			return Comparison{}, err
		}
		return CompareMonitor(liveAsked, shadowAsked, saw, usage), nil
	}
	live, err := records.JournalOf(ctx, "public", from, to)
	if err != nil {
		return Comparison{}, err
	}
	mine, err := records.JournalOf(ctx, role.Schema(), from, to)
	if err != nil {
		return Comparison{}, err
	}
	return CompareTrader(live, mine, liveAsked, shadowAsked, usage), nil
}
