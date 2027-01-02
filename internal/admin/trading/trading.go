// Package trading is what the console shows of WATA's trading: the dashboard's overview, the positions and what each was
// drawn from, the orders and what Saxo refused, each signal's way, how trades ended and what they made.
package trading

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/calendar"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
	"github.com/IOITI/wata/internal/web"
)

// Pages are those of WATA's trading.
type Pages struct {
	Book   *book.Book
	Config *config.Config
	Zone   *time.Location // the trading timezone
	// Written is config.json as it is now, which may have been saved since the console started.
	Written func() (*pyjson.Object, error)
	// RunsWith is config.json as the position monitor runs with it, as it was when it started: false when that is not known.
	RunsWith func(ctx context.Context) (*pyjson.Object, bool)
	// Beats are what the services last said of themselves.
	Beats func(ctx context.Context) (map[string]health.Beat, error)
	// SetAt says where a path of the configuration is set, for the pages' links.
	SetAt func(path string) any
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/overview", p.overview)
	doors.SignedIn.Get("/api/market-calendar", p.calendar)
	doors.SignedIn.Get("/api/positions", p.positions)
	doors.SignedIn.Get("/api/positions/{position_id}/chart", p.chart)
	doors.SignedIn.Get("/api/positions/{position_id}", p.position)
	doors.SignedIn.Get("/api/signals/{ref}", p.signal)
	doors.SignedIn.Get("/api/orders", p.orders)
	doors.SignedIn.Get("/api/execution", p.execution)
	doors.SignedIn.Get("/api/journal", p.journal)
	doors.SignedIn.Get("/api/exits", p.exits)
	doors.SignedIn.Get("/api/report", p.report)
	doors.SignedIn.Get("/api/performance", p.performance)
}

type nothing struct{}

// period is some days, asked for as from and to.
type period struct {
	From *pytime.Date `query:"from"`
	To   *pytime.Date `query:"to"`
}

func (p *period) days() book.Days { return book.Days{From: p.From, To: p.To} }

// of names the days asked for in an answer, before what is said of them.
func (p *Pages) of(asked *period, said *pyjson.Object) *pyjson.Object {
	answer := pyjson.Obj("from", pyjson.OrNull(asked.From), "to", pyjson.OrNull(asked.To), "timezone", p.Zone.String())
	for key, value := range said.All() {
		answer.Set(key, value)
	}
	return answer
}

func (p *Pages) overview(r *http.Request, _ *nothing) (any, error) { return p.Overview(r.Context()) }

func (p *Pages) calendar(*http.Request, *nothing) (any, error) {
	return calendar.Blocked(calendar.SettingsOf(p.Config, p.Zone), time.Now(), p.SetAt), nil
}

// positions lists a page of them. The open ones come whole whatever is asked: they are few, and are held now, whichever day
// they were opened on.
func (p *Pages) positions(r *http.Request, in *struct {
	Status *string `query:"status" pattern:"^(open|closed)$"`
	period
	Limit      int64     `query:"limit" default:"500" ge:"1" le:"2000"`
	Offset     int64     `query:"offset" default:"0" ge:"0"`
	Sort       *string   `query:"sort" pattern:"^(instrument_name|action|position_amount|position_open_price|position_close_price|position_close_reason|position_profit_loss|position_total_performance_percent|position_max_performance_percent|position_min_performance_percent|position_status|execution_time_open|execution_time_close)$"`
	Direction  string    `query:"direction" default:"desc" pattern:"^(asc|desc)$"`
	Words      *string   `query:"q" max_length:"100"`
	Directions *[]string `query:"action" max_length:"8"`
},
) (any, error) {
	asked := book.Asked{Days: in.days(), Limit: int(in.Limit), Offset: int(in.Offset), Ascending: in.Direction == "asc"}
	if in.Status != nil {
		if *in.Status == "open" {
			held, err := p.open(r.Context(), pytime.Now())
			return pyjson.Obj("items", held, "total", len(held)), err
		}
		asked.Status = book.Closed
	}
	if in.Sort != nil {
		asked.Sort = *in.Sort
	}
	if in.Words != nil {
		asked.Words = *in.Words
	}
	if in.Directions != nil {
		asked.Directions = *in.Directions
	}
	positions, total, err := p.Book.Positions(r.Context(), asked)
	if err == nil {
		err = p.asHeld(r.Context(), positions)
	}
	return pyjson.Obj("items", positions, "total", total), err
}

// asHeld puts what is said of an open position in the place of those of a list that are open.
func (p *Pages) asHeld(ctx context.Context, listed []*pyjson.Object) error {
	if !slices.ContainsFunc(listed, func(one *pyjson.Object) bool { return one.Get("position_status") == book.Open }) {
		return nil
	}
	held, err := p.open(ctx, pytime.Now())
	for i, one := range listed {
		for _, position := range held {
			if position.Get("position_id") == one.Get("position_id") {
				listed[i] = position
			}
		}
	}
	return err
}

type one struct {
	ID string `path:"position_id"`
}

var noPosition = web.Refuse(http.StatusNotFound, "Position not found")

func (p *Pages) position(r *http.Request, in *one) (any, error) {
	position, err := p.Book.Position(r.Context(), in.ID)
	if err != nil {
		return nil, err
	}
	if position == nil {
		return nil, noPosition
	}
	return position.Object(), nil
}

// chart is what a position is drawn on: its turbo as the price recorder kept it, the index of its indice under it, the day
// it was opened and the signal that opened it.
func (p *Pages) chart(r *http.Request, in *one) (any, error) {
	drawn, err := p.Book.Drawn(r.Context(), in.ID)
	if err != nil {
		return nil, err
	}
	if drawn == nil {
		return nil, noPosition
	}
	var recorded, index, day any
	if drawn.Instrument != nil {
		recorded = "saxo/" + strconv.FormatInt(*drawn.Instrument, 10)
	}
	taken, _ := p.Config.Rule("allowed_indices").Get("indice_ids").(*pyjson.Object)
	for name := range taken.Keys() {
		index = IndexAsset(p.Config, name)
		break
	}
	if drawn.Opened != nil {
		day = pytime.DateOf(drawn.Opened.In(p.Zone)).String()
	}
	return pyjson.Obj("turbo", recorded, "index", index, "day", day, "signal", pyjson.ObjectOrNull(drawn.Signal)), nil
}

// IndexAsset is the asset an indice's days are drawn on: as the Capital.com feed records it, or Dukascopy's history while
// the feed is off.
func IndexAsset(c *config.Config, indice string) string {
	if epic := turbo.IndexEpic(c.Section("trade.config.capital_feed"), indice); epic != "" {
		return "capital/" + epic
	}
	return "dukascopy/" + indice
}

// signal is one signal's way to WATA, and what it gave.
func (p *Pages) signal(r *http.Request, in *struct {
	Address string `path:"ref"`
},
) (any, error) {
	unknown := web.Refuse(http.StatusNotFound, "Signal not found")
	signal, is := book.ParseSignal(in.Address)
	if !is {
		return nil, unknown
	}
	way, err := p.Book.Way(r.Context(), signal)
	if err != nil {
		return nil, err
	}
	if answer := way.Object(); answer != nil {
		return answer, nil
	}
	return nil, unknown
}

func (p *Pages) orders(r *http.Request, in *struct {
	period
	Limit int64 `query:"limit" default:"500" ge:"1" le:"2000"`
},
) (any, error) {
	orders, total, refusals, err := p.Book.Orders(r.Context(), in.days(), int(in.Limit))
	return pyjson.Obj("items", orders, "total", total, "refusals", refusals), err
}

// execution is what each real trade lost between its signal and its fills.
func (p *Pages) execution(r *http.Request, in *period) (any, error) {
	read, err := ledger.Read(r.Context(), p.Book.DB, p.Zone, in.From, in.To)
	if err != nil {
		return nil, err
	}
	return read.Object(), nil
}

// journal is what the trader did with each signal it received, the last one first, and how many there were.
func (p *Pages) journal(r *http.Request, in *struct {
	period
	Limit int64 `query:"limit" default:"200" ge:"1" le:"2000"`
},
) (any, error) {
	signals, err := p.Book.Journal(r.Context(), in.days(), int(in.Limit))
	if err != nil {
		return nil, err
	}
	total, err := p.Book.Decided(r.Context(), in.days())
	return pyjson.Obj("items", signals, "total", total), err
}

func (p *Pages) exits(r *http.Request, in *period) (any, error) {
	exits, err := p.Book.Exits(r.Context(), in.days())
	if err != nil {
		return nil, err
	}
	return p.of(in, exits), nil
}

func (p *Pages) performance(r *http.Request, in *period) (any, error) {
	performance, err := p.Book.Performance(r.Context(), in.days())
	if err != nil {
		return nil, err
	}
	return p.of(in, performance.Object()), nil
}

// report gives the figures of a day's report, today's when no day is asked for.
func (p *Pages) report(r *http.Request, in *struct {
	Day *pytime.Date `query:"day"`
},
) (any, error) {
	day := pytime.DateOf(pytime.Now()) // as the services count it: UTC's
	if in.Day != nil {
		if day = *in.Day; day.After(pytime.DateOf(time.Now().In(p.Zone))) {
			return nil, web.Refuse(http.StatusUnprocessableEntity, "A report is of a day that has begun")
		}
	}
	return p.Book.Report(r.Context(), day, p.milestones())
}

// milestones are the balances to reach that the configuration names.
func (p *Pages) milestones() []pynum.Number {
	named, _ := p.Config.Value("reporting.milestones_eur").([]any)
	var balances []pynum.Number
	for _, one := range named {
		if balance, is := pyjson.Kept(one); is {
			balances = append(balances, balance)
		}
	}
	return balances
}
