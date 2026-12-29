package postgres_test

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

const noMoment = `"0001-01-01T00:00:00Z"`

// The bot answers before any service has made its tables, and on tables that hold nothing yet.
func TestWhatNoServiceHasWrittenIsShownEmpty(t *testing.T) {
	db, _ := opened(t)
	for _, made := range []bool{false, true} {
		ctx := t.Context()
		if made {
			done(t, db.CreateTables(ctx), db.CreatePriceTables(ctx), db.CreateCapitalTables(ctx), db.CreateEngineTables(ctx))
		}
		beats, err := db.Heartbeats(ctx)
		gives(t, "the heartbeats", beats, err, "{}")
		state, err := db.ShownRiskState(ctx)
		gives(t, "the pause", state, err, `{"LastLoss":`+noMoment+`,"PausedSince":`+noMoment+`,"PausedByAccountGuard":`+noMoment+`,"PausedByEdgeGuard":`+noMoment+`,"ResumedAt":`+noMoment+`}`)
		feed, err := db.CapitalFeedSign(ctx)
		gives(t, "the feed's sign", feed, err, `{"At":`+noMoment+`,"State":""}`)
		engine, err := db.EngineSign(ctx)
		gives(t, "the engine's sign", engine, err, `{"At":`+noMoment+`,"State":""}`)
		at, bars, err := db.RecorderSign(ctx)
		gives(t, "the recorder's sign", []any{at, bars}, err, `[`+noMoment+`,0]`)
		held, err := db.ShownPositions(ctx)
		gives(t, "the open positions", held, err, "null")
		count, err := db.OpenedBetween(ctx, time.Time{}.AddDate(2000, 0, 0), time.Now())
		gives(t, "how many were opened", count, err, "0")
		closed, err := db.ClosuresBetween(ctx, time.Time{}.AddDate(2000, 0, 0), time.Now())
		decided, wrong := db.LastDecisions(ctx, 9)
		if err != nil || wrong != nil || len(closed)+len(decided) != 0 {
			t.Errorf("closed: %v, %v; decided: %v, %v", closed, err, decided, wrong)
		}
	}
}

func TestWhatTheOperatorIsShown(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables, (*postgres.DB).CreatePriceTables, (*postgres.DB).CreateCapitalTables, (*postgres.DB).CreateEngineTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)

	done(t, db.Beat(ctx, "trader", at, "1.4.0", pyjson.Obj("polls", 3)), db.Beat(ctx, "position_monitor", at, "", nil))
	beats, err := db.Heartbeats(ctx)
	if err != nil || len(beats) != 2 || beats["trader"].Version != "1.4.0" || beats["trader"].Figures.Get("polls") != int64(3) || time.Since(beats["trader"].At).Abs() > time.Minute || beats["position_monitor"].Version != "" {
		t.Errorf("the heartbeats: %+v, %v", beats, err)
	}
	done(t, db.PauseByAccountGuard(ctx, at))
	state, err := db.ShownRiskState(ctx)
	if err != nil || !state.PausedSince.Equal(at) || !state.PausedByAccountGuard.Equal(at) {
		t.Errorf("the pause: %+v, %v", state, err)
	}
	done(t, db.WriteFeedState(ctx, postgres.FeedState{UpdatedAt: at, StartedAt: at, State: "streaming"}), db.WriteEngineState(ctx, postgres.EngineState{UpdatedAt: at.Add(time.Second), StartedAt: at, State: "running"}))
	feed, err := db.CapitalFeedSign(ctx)
	gives(t, "the feed's sign", feed, err, `{"At":"2026-11-18T14:10:00Z","State":"streaming"}`)
	engine, err := db.EngineSign(ctx)
	gives(t, "the engine's sign", engine, err, `{"At":"2026-11-18T14:10:01Z","State":"running"}`)
	write(t, rows, "INSERT INTO price_recorder_coverage (ts, feed_ok, instruments, bars) VALUES ('2026-11-18T14:10:00Z', true, 40, 38), ('2026-11-18T14:09:50Z', true, 41, 41)")
	last, bars, err := db.RecorderSign(ctx)
	gives(t, "the recorder's sign", []any{last, bars}, err, `["2026-11-18T14:10:00Z",38]`)

	position := func(id, status string, opened time.Time) {
		t.Helper()
		done(t, db.RecordPosition(ctx, postgres.Position{ID: id, Direction: "long", Amount: new(40), OpenPrice: new(5.05), Status: status, OpenedAt: opened, Instrument: postgres.Instrument{Name: new("A turbo")}}))
	}
	position("younger", "Open", at.Add(time.Minute))
	position("older", "Open", at)
	position("sold", "Open", at.Add(-time.Minute))
	position("being sold", "Closing", at)
	done(t, db.KeepBest(ctx, "older", 2.5), db.KeepWorst(ctx, "older", -1.5), db.KeepWorst(ctx, "sold", -9),
		db.RecordClosure(ctx, "sold", postgres.Closure{Percent: new(1.25), Profit: new(3.5), Reason: "Take-profit", At: at.Add(time.Hour)}))
	value := postgres.LiveValue{PositionID: "older", Bid: 5.1, Percent: 0.99, SeenAt: at.Add(2 * time.Second)}
	done(t, db.ReplaceLiveValues(ctx, []postgres.LiveValue{{PositionID: "sold", Bid: 1, Percent: 1, SeenAt: at}, {PositionID: "older", Bid: 1, Percent: 1, SeenAt: at}}), db.ReplaceLiveValues(ctx, []postgres.LiveValue{value}))
	holds(t, rows, "position_live_value", `{"bid": 5.1, "observed_at": "2026-11-18T14:10:02Z", "position_id": "older", "performance_percent": 0.99}`)
	held, err := db.ShownPositions(ctx)
	gives(t, "the open positions", held, err,
		`[{"ID":"older","Direction":"long","Name":"A turbo","Amount":40,"OpenPrice":5.05,"OpenedAt":"2026-11-18T14:10:00Z","Best":2.5,"Worst":-1.5,"Bid":5.1,"Percent":0.99,"SeenAt":"2026-11-18T14:10:02Z"},`+
			`{"ID":"younger","Direction":"long","Name":"A turbo","Amount":40,"OpenPrice":5.05,"OpenedAt":"2026-11-18T14:11:00Z","Best":null,"Worst":null,"Bid":null,"Percent":null,"SeenAt":`+noMoment+`}]`)
	done(t, db.ReplaceLiveValues(ctx, nil))
	holds(t, rows, "position_live_value")

	closures := func(from, until time.Time, want string) {
		t.Helper()
		closed, err := db.ClosuresBetween(ctx, from, until)
		gives(t, "the closures", closed, err, want)
	}
	const sale = `[{"Direction":"long","OpenedAt":"2026-11-18T14:09:00Z","ClosedAt":"2026-11-18T15:10:00Z","Percent":1.25,"Profit":3.5,"Reason":"Take-profit"}]`
	closures(at.Add(time.Hour), at.Add(time.Hour+1000), sale)
	closures(at, at.Add(time.Hour), "[]")
	// Two sold in one moment come by their ids, and one that is being sold is not closed yet.
	write(t, rows, `INSERT INTO turbo_data_position (position_id, position_status, execution_time_open, execution_time_close, position_close_reason)
		VALUES ('z', 'Closed', '2026-10-01T10:00:00Z', '2026-10-01T11:00:00Z', 'last'), ('y', 'Closed', '2026-10-01T10:00:00Z', '2026-10-01T11:00:00Z', 'middle'),
			('b', 'Closing', '2026-10-01T10:00:00Z', '2026-10-01T10:30:00Z', 'not yet'), ('c', 'Closed', '2026-10-01T10:00:00Z', '2026-10-01T10:00:01Z', 'first')`)
	early, err := db.ClosuresBetween(ctx, at.AddDate(0, -2, 0), at)
	if err != nil || len(early) != 3 || early[0].Reason != "first" || early[1].Reason != "middle" || early[2].Reason != "last" {
		t.Errorf("sold in one moment: %+v, %v", early, err)
	}
	for from, want := range map[time.Time]string{at.Add(-time.Hour): "3", at: "2", at.Add(time.Microsecond): "0"} {
		count, err := db.OpenedBetween(ctx, from, at.Add(time.Minute))
		gives(t, "how many were opened", count, err, want)
	}
}
