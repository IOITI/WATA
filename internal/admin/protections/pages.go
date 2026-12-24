package protections

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/edgeguard"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Judge is what Edge Watch gives of its judgements.
type Judge interface {
	Judgements(ctx context.Context, maxAge time.Duration) (*edgeguard.Judgements, error)
}

// Protections serve a rule's protections. Every field is needed but Linked and Watch.
type Protections struct {
	Rules      *pine.Rules
	ConfigPath string
	Zone       *time.Location // the admin's timezone
	Runs       *backtests.Runs
	// Linked is the run of the configuration linked to a rule, nil without one.
	Linked func(rule string) (*pyjson.Object, error)
	Watch  Judge
	On     bool // admin.backtests_enabled

	Webhook  func(ctx context.Context) (*pyjson.Object, error)
	Saxo     func(ctx context.Context) (*pyjson.Object, error)
	Beats    func(ctx context.Context) (map[string]health.Beat, error)
	Risk     func(ctx context.Context) (postgres.RiskState, error)
	Balance  func(ctx context.Context) (*float64, error)
	Telegram func(ctx context.Context) (set, known bool)
	Log      *slog.Logger
	Now      func() time.Time
}

func (p *Protections) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return pytime.Now()
}

func (p *Protections) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/ta/rules/{rule_id}/protections", p.read)
}

// ofRun are a run's entries.
func (p *Protections) ofRun(id string) ([]Entry, error) {
	trades, err := p.Runs.Trades(id)
	if err != nil {
		return nil, err
	}
	signals, err := p.Runs.Signals(id)
	if err != nil {
		return nil, err
	}
	return EntriesOf(trades, signals), nil
}

// entries are what the account is set against: the newest run of the backtest configuration linked to the rule, else its
// days on paper of the last ones; and what they are.
func (p *Protections) entries(rule string) ([]Entry, any, error) {
	if p.Runs == nil || !p.On {
		return []Entry{}, nil, nil
	}
	if p.Linked != nil {
		linked, err := p.Linked(rule)
		if err != nil {
			return nil, nil, err
		}
		if linked != nil {
			found, err := p.ofRun(linked.Text("id"))
			if err != nil {
				return nil, nil, err
			}
			return found, pyjson.Obj("kind", "backtest", "run_id", linked.Get("id"), "name", linked.Get("name"),
				"first_day", linked.Get("from"), "last_day", linked.Get("to")), nil
		}
	}
	index := p.Runs.PaperIndex().In(rule)
	var days []string
	if index != nil {
		days = slices.Collect(index.Keys())
	}
	slices.Sort(days)
	slices.Reverse(days)
	found, read := []Entry{}, []string{}
	for _, day := range days[:min(len(days), paperDays)] {
		id := index.Text(day)
		if id == "" { // no entry signal came that day
			read = append(read, day)
			continue
		}
		state, err := p.Runs.StateOf(id)
		var of []Entry
		if err == nil {
			if state.Get("state") != string(backtests.Done) {
				continue
			}
			of, err = p.ofRun(id)
		}
		if errors.Is(err, backtests.ErrUnknown) || refuse.Is(err, refuse.NotPossible) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		found = append(found, of...)
		read = append(read, day)
	}
	if len(read) == 0 {
		return []Entry{}, nil, nil
	}
	sortByTime(found)
	plural := "s"
	if len(read) == 1 {
		plural = ""
	}
	return found, pyjson.Obj("kind", "paper", "name", "its "+strconv.Itoa(len(read))+" day"+plural+" on paper",
		"first_day", slices.Min(read), "last_day", slices.Max(read)), nil
}

func (p *Protections) whatIf(rule string, value *float64) (*pyjson.Object, error) {
	entries, source, err := p.entries(rule)
	if err != nil {
		return nil, err
	}
	live, err := p.Runs.Live(nil)
	if err != nil {
		return nil, err
	}
	return FundsWhatIf(&live, value, entries, source)
}

func (p *Protections) config() (*pyjson.Object, error) {
	content, err := os.ReadFile(p.ConfigPath)
	if err != nil {
		return nil, errors.New(pytext.OSError(err))
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, err
	}
	return object(value), nil
}

// Of is a rule's protections: each one read on its own, and one that cannot be read said so.
func (p *Protections) Of(ctx context.Context, ruleID string) (*pyjson.Object, error) {
	found, err := p.Rules.Rule(ruleID)
	if errors.Is(err, pine.ErrNotFound) {
		return nil, web.Refuse(http.StatusNotFound, err.Error())
	}
	if err != nil {
		return nil, err
	}
	rule := found.Kept
	config, err := p.config()
	if err != nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The configuration cannot be read: "+err.Error())
	}
	today := pytime.DateOf(p.now().In(p.Zone))
	checks := map[string]*pyjson.Object{}

	if webhook, err := p.Webhook(ctx); err != nil {
		checks["signal_source"] = notRead("signal_source", "Signal source", err)
	} else {
		checks["signal_source"] = signalSource(rule, webhook)
	}

	checks["saxo"] = func() *pyjson.Object {
		status, err := p.Saxo(ctx)
		if err != nil {
			return notRead("saxo", "Saxo login and session", err)
		}
		beats, err := p.Beats(ctx)
		if err != nil {
			return notRead("saxo", "Saxo login and session", err)
		}
		session := beats["trader"].Figures.In("saxo_session")
		wanted := config.In("trade").In("config").In("saxo_session").Get("full_trading_level") == true
		return saxoCheck(status, session, wanted)
	}()

	if state, err := p.Risk(ctx); err != nil {
		checks["paused"] = notRead("paused", "New entries", err)
	} else {
		checks["paused"] = pausedCheck(state.PausedSince, !state.PausedByAccountGuard.IsZero(),
			!state.PausedByEdgeGuard.IsZero(), p.Zone)
	}

	value, err := p.Balance(ctx)
	if err != nil {
		p.Log.Warn("The protections could not read the account's value: " + err.Error())
		value = nil
	}
	var funds any
	if whatIf, err := p.whatIf(ruleID, value); err != nil {
		checks["funds"] = notRead("funds", "What the account buys", err)
	} else {
		funds = whatIf
		checks["funds"] = fundsCheck(whatIf)
	}

	checks["day_limits"] = dayLimits(config)
	checks["breakers"] = breakersCheck(config)
	checks["account_guard"] = accountGuard(config, value)

	risk := ruleConfig(config, riskRule)
	facts := guardFacts{
		enabled: p.Watch != nil && p.On, on: object(risk).Get("pause_when_edge_broken") == true,
		riskRule: risk != nil, leastTrades: 20,
	}
	checks["edge_guard"] = func() *pyjson.Object {
		if facts.enabled {
			judged, err := p.Watch.Judgements(ctx, edgeguard.Fresh)
			if err != nil {
				return notRead("edge_guard", "Edge guard", err)
			}
			if entry := judged.Rule(ruleID); entry != nil {
				facts.entry = entry.Object()
			}
			facts.liveReference = judged.Live != nil
			if least, is := pyjson.Real(judged.Guard().Get("least_trades")); is && least != 0 {
				facts.leastTrades = int(least)
			}
		}
		return edgeGuard(rule, facts)
	}()

	checks["release_window"] = releaseWindow(config, market.News(), today)
	checks["telegram"] = telegram(p.Telegram(ctx))

	return pyjson.Obj("rule", ruleID, "checks", ordered(checks), "funds", funds,
		"read_at", pytime.ISO(p.now().UTC())), nil
}

func (p *Protections) read(r *http.Request, in *struct {
	ID string `path:"rule_id"`
},
) (any, error) {
	return p.Of(r.Context(), in.ID)
}
