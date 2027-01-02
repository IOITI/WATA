package livechecks

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/calibration"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

var runID = regexp.MustCompile(`\d{8}-\d{6}-[0-9a-f]{6}`)

// named gives the ids of the runs a play makes by the order they appear in: they are drawn at random.
type named struct {
	known map[string]bool
	names map[string]string
}

func (n *named) text(text string) string {
	return runID.ReplaceAllStringFunc(text, func(run string) string {
		if n.known[run] {
			return run
		}
		if n.names[run] == "" {
			n.names[run] = fmt.Sprintf("made-%d", len(n.names)+1)
		}
		return n.names[run]
	})
}

type stepped struct {
	Later, Hour, Rows, Seed int
	Ops                     [][]string
	Samples                 string
	Balance                 *reference.Float
	Down, Nightly, Busy     bool
	Finish                  *string
	Files                   map[string]string
}

// drawn are the signals a rule raised, the positions they opened and what the ledger measured, as the Python play draws
// them; it is also what the live check reads of the database.
type drawn struct {
	step *stepped
	down error
}

func (d drawn) signals(rule string) (rows, positions []*pyjson.Object, measured []*ledger.Trade) {
	start := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	stamp := func(number int) string {
		return start.Add(time.Duration(5*number) * time.Minute).Format("2006-01-02T15:04:05Z")
	}
	figure := func(x float64) *float64 { return &x }
	rows, positions, measured = []*pyjson.Object{}, []*pyjson.Object{}, []*ledger.Trade{}
	count, seed := d.step.Rows, d.step.Seed
	for number := range count {
		at := stamp(number)
		var position any
		if number%9 != 8 {
			position = number + 1
		}
		bar := number
		if number%13 == 12 {
			bar--
		}
		mode, action := "live", "long"
		if number%7 == 6 {
			mode = "shadow"
		}
		if number%11 == 10 {
			action = "close-position"
		}
		rows = append(rows, pyjson.Obj("id", count-number, "rule_id", rule, "mode", mode, "bar_time", stamp(bar),
			"alert_title", "Up", "bar_closed_at", at, "raised_at", at, "sent_at", at, "action", action, "outcome", "sent",
			"signal_uuid", fmt.Sprintf("u%d", number),
			"trader", pyjson.Obj("outcome", "executed", "position_id", position, "decided_at", at)))
		if position == nil {
			continue
		}
		positions = append(positions, pyjson.Obj("position_id", position, "action", "long", "execution_time_open", at,
			"execution_time_close", at, "position_open_price", 10.0, "position_close_price", 10.5,
			"position_close_reason", "Stop Loss", "position_total_performance_percent", (seed+number)%7-3))
		if number%8 != 7 {
			decided := "bid"
			trade := &ledger.Trade{ID: fmt.Sprint(position), SignalToReceived: figure(float64((seed*3+number*7)%23) / 10),
				PriceDecided: figure(10.4), AskDecided: figure(10.0), DecidedOn: &decided,
				EntrySlippage: figure(float64((seed+number)%5) / 10), ExitSlippage: figure(float64(number%3) / 10),
				Delay: figure(0.1)}
			if number%10 != 9 {
				trade.ReceivedToOrder = figure(float64((seed+number*3)%11) / 20)
			}
			measured = append(measured, trade)
		}
	}
	return rows, positions, measured
}

func (d drawn) Raised(_ context.Context, rule string, _, _ pytime.Date, _ int) ([]*pyjson.Object, error) {
	if d.step.Down {
		return nil, d.down
	}
	rows, _, _ := d.signals(rule)
	return rows, nil
}

func (d drawn) Closed(context.Context, pytime.Date, pytime.Date) ([]*pyjson.Object, error) {
	_, positions, _ := d.signals("")
	return positions, nil
}

func (d drawn) Ledger(context.Context, *time.Location, pytime.Date, pytime.Date) ([]*ledger.Trade, error) {
	_, _, measured := d.signals("")
	return measured, nil
}

func (d drawn) EngineStarts(context.Context, time.Time, time.Time) ([]any, any, error) {
	return nil, nil, nil
}

func (d drawn) Balance(context.Context) (*float64, error) { return (*float64)(d.step.Balance), nil }

func samplesOf(kind string) simulated.Samples {
	// Every measure there, as WATA's own have them.
	found := simulated.Samples{}
	for name := range calibration.Object(found).All() {
		found[name] = []float64{}
	}
	if kind == "none" {
		return found
	}
	count := 12
	if kind == "short" {
		count = 3
	}
	names := []string{"order_seconds", "slippage_buy", "slippage_sell"}
	if kind == "fill" {
		names = append(names, "slippage_buy_next", "slippage_sell_next", "slippage_exit")
	}
	for _, name := range names {
		for number := range count {
			found[name] = append(found[name], math.Round(float64(number+1))/100)
		}
	}
	return found
}

func digest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text)))[:16] }

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func TestPythonPlaysTheSameLiveChecks(t *testing.T) {
	db, err := postgres.Open("postgresql://nobody@127.0.0.1:1/nothing", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, down := db.RiskState(t.Context())
	if !postgres.Failed(down) {
		t.Fatalf("no failure of the database: %v", down)
	}
	reference.Each(t, "plays", func(c struct {
		Config, Rules string
		Files         map[string]string
		Steps         []stepped
		Answers       []string
	}) error {
		folder := t.TempDir()
		root, config := filepath.Join(folder, "backtests"), filepath.Join(folder, "config.json")
		write := func(path, content string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		read := func(parts ...string) string {
			content, err := os.ReadFile(filepath.Join(append([]string{root}, parts...)...))
			if err != nil {
				return ""
			}
			return string(content)
		}
		parsed := func(text string) *pyjson.Object {
			value, err := pyjson.UnmarshalString(text)
			if err != nil {
				t.Fatal(err)
			}
			object, _ := value.(*pyjson.Object)
			return object
		}
		write(config, c.Config)
		write(filepath.Join(folder, "ta", "rules.json"), c.Rules)
		for name, content := range c.Files {
			write(filepath.Join(root, name), content)
		}
		names := &named{known: map[string]bool{}, names: map[string]string{}}
		for n := range 100 {
			if n < 10 {
				names.known[fmt.Sprintf("20261001-100000-%06x", n)] = true
			}
			names.known[fmt.Sprintf("20261003-100000-%06x", n)] = true
		}
		now := time.Date(2026, 11, 4, 21, 0, 0, 0, time.UTC)
		var step stepped
		log := slog.New(slog.DiscardHandler)
		var runs *backtests.Runs
		var checks *Checks
		made := func() {
			clock := func() time.Time { return now }
			runs = backtests.New(backtests.Options{Folder: root, Prices: filepath.Join(folder, "prices"), Config: config,
				Code: "c", Log: log, Now: clock})
			checks = &Checks{
				Runs: runs, Rules: pine.NewRules(pine.NewScripts(filepath.Join(folder, "ta"))),
				Records: drawn{step: &step, down: down}, ConfigPath: config, Log: log, Now: clock,
				NightlyDue: func(time.Time) (bool, error) { return step.Nightly, nil },
				Measured: func(context.Context) (*backtests.Orders, error) {
					first, err := pytime.ParseDate("2026-08-01")
					if err != nil {
						return nil, err
					}
					last, err := pytime.ParseDate("2026-11-01")
					return &backtests.Orders{From: first, To: last, Samples: samplesOf(step.Samples)}, err
				},
			}
		}
		listed := func() map[string]bool {
			entries, err := os.ReadDir(filepath.Join(root, "runs"))
			if err != nil {
				t.Fatal(err)
			}
			found := map[string]bool{}
			for _, entry := range entries {
				found[entry.Name()] = true
			}
			return found
		}
		askedRuns := func() []string {
			var found []string
			if text := read("live_check", "calibrated.json"); text != "" {
				for _, value := range parsed(text).All() {
					if entry, is := value.(*pyjson.Object); is && entry.Text("run") != "" && entry.Get("run") != nil {
						found = append(found, entry.Text("run"))
					}
				}
			}
			return found
		}

		var answered int
		for _, planned := range c.Steps {
			step = planned
			now = now.AddDate(0, 0, step.Later)
			now = time.Date(now.Year(), now.Month(), now.Day(), step.Hour, 0, 0, 0, time.UTC)
			if step.Finish != nil {
				for _, run := range askedRuns() {
					path := filepath.Join(root, "runs", run)
					if status := read("runs", run, "status.json"); status == "" || parsed(status).Get("state") != "queued" {
						continue
					}
					if *step.Finish == "removed" {
						if err := os.RemoveAll(path); err != nil {
							return err
						}
						continue
					}
					write(filepath.Join(path, "status.json"), written(pyjson.Obj("state", *step.Finish)))
					write(filepath.Join(path, "summary.json"), `{"made_with": {"code": "c"}, "figures": {}}`)
					for name, content := range step.Files {
						write(filepath.Join(path, name), content)
					}
				}
			}
			made()
			said, refused := []any{}, []any{}
			for _, op := range step.Ops {
				var err error
				switch op[0] {
				case "link":
					configuration := op[2]
					if runID.MatchString(configuration) {
						configuration = runs.ConfigurationOf(op[2])
						if configuration == "" {
							configuration = "none"
						}
					}
					var found *pyjson.Object
					if found, err = checks.Link(op[1], configuration); err == nil {
						said = append(said, []any{"linked", found})
					}
				case "unlink":
					if err = checks.Unlink(op[1]); err == nil {
						said = append(said, []any{"unlinked"})
					}
				case "candidates":
					var found []*pyjson.Object
					if found, err = checks.Candidates(op[1]); err == nil {
						said = append(said, []any{"candidates", found})
					}
				case "summary":
					var period [2]*pytime.Date
					for i, text := range op[2:] {
						if text == "" {
							continue
						}
						day, err := pytime.ParseDate(text)
						if err != nil {
							return err
						}
						period[i] = &day
					}
					var found *pyjson.Object
					if found, err = checks.Summary(context.Background(), op[1], period[0], period[1]); err == nil {
						said = append(said, []any{"summary", found})
					}
				case "day":
					day, bad := pytime.ParseDate(op[2])
					if bad != nil {
						return bad
					}
					var found *pyjson.Object
					if found, err = checks.Day(context.Background(), op[1], day); err == nil {
						said = append(said, []any{"day", found})
					}
				case "newer":
					source := filepath.Join(root, "runs", op[1])
					if _, gone := os.Stat(source); gone == nil {
						again := filepath.Join(root, "runs", fmt.Sprintf("20261003-100000-%06x", answered))
						if err := os.CopyFS(again, os.DirFS(source)); err != nil {
							return err
						}
					}
				default:
					for _, run := range askedRuns() {
						path := filepath.Join(root, "runs", run)
						if _, gone := os.Stat(path); gone != nil {
							continue
						}
						switch op[0] {
						case "favourite":
							write(filepath.Join(path, "request.json"), written(parsed(read("runs", run, "request.json")).Set("favourite", true)))
						case "reference":
							write(filepath.Join(root, "paper", "references.json"), written(pyjson.Obj("live", run)))
						default:
							write(filepath.Join(path, "status.json"), `{"state": "interrupted"}`)
						}
					}
				}
				if err != nil {
					message := ""
					if refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible) {
						message = err.Error()
					}
					one := []any{"refused", op[0], message}
					said, refused = append(said, one), append(refused, one)
				}
			}
			before := listed()
			if step.Busy {
				first, err := pytime.ParseDate("2026-09-01")
				if err != nil {
					return err
				}
				// Whatever comes of it: a run of the operator's waits in the line.
				_, _ = runs.Extend("20261001-100000-000001", &backtests.Again{First: first, Last: first.Add(1), Name: "Busy",
					Nightly: pyjson.Obj("configuration", "x"), Signals: []*pyjson.Object{pyjson.Obj("action", "long")},
					Positions: []*pyjson.Object{}})
				before = listed()
			}
			asked, err := checks.CatchUp(context.Background())
			if err != nil {
				return err
			}
			after := listed()
			var fresh, missing []string
			for run := range after {
				if !before[run] {
					fresh = append(fresh, run)
				}
			}
			for run := range before {
				if !after[run] {
					missing = append(missing, run)
				}
			}
			slices.Sort(fresh)
			slices.Sort(missing)
			added := []any{}
			for _, run := range fresh {
				one := []any{names.text(run)}
				for _, name := range []string{"request.json", "settings.json", "execution.json"} {
					one = append(one, digest(names.text(read("runs", run, name))))
				}
				added = append(added, one)
			}
			gone := []string{}
			for _, run := range missing {
				gone = append(gone, names.text(run))
			}
			slices.Sort(gone)
			histories := []string{}
			for _, rule := range []string{"a1b2c3d4e5f6", "0f1e2d3c4b5a"} {
				histories = append(histories, digest(reference.Spaced(names.text(read("live_check", rule, "calibration.jsonl")))))
			}
			count := 0
			if asked {
				count = 1
			}
			saidDigest := digest(reference.Spaced(reference.Uncounted(names.text(written(said)))))
			got := names.text(written(pyjson.Obj("said", saidDigest, "refused", refused, "asked", count, "new", added,
				"gone", gone, "calibrated", read("live_check", "calibrated.json"),
				"links", digest(read("live_check", "links.json")), "history", histories)))
			want := ""
			if answered < len(c.Answers) {
				want = c.Answers[answered]
			}
			if got != want {
				at := 0
				for at < min(len(got), len(want)) && got[at] == want[at] {
					at++
				}
				from := max(0, at-200)
				return reference.Different(fmt.Sprintf("step %d %s", answered, fmt.Sprint(step.Ops)), got[from:], want[from:])
			}
			answered++
		}
		return nil
	})
}
