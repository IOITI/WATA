package postgres_test

import (
	"context"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
)

// Asked to stop while a row waits for another server, PostgreSQL says that all went well: the row is here, and nowhere else.
func TestARowThatTheOtherServerDidNotConfirmIsNotSaidToBe(t *testing.T) {
	s := postgrestest.Start(t, map[string]string{"synchronous_commit": "remote_write"})
	db, prices := s.Database().Open(t, nil), s.Database().Open(t, postgres.HereAlone)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	purchase := func(id string) postgres.OrderRequest {
		uic, amount := 90, 3.0
		return postgres.OrderRequest{ID: id, RequestedAt: time.Now(), Operation: "place", Purpose: "open", Direction: "long",
			Instrument: postgres.Instrument{UIC: &uic}, Amount: &amount, Outcome: "no_answer"}
	}
	within := func(long time.Duration, do func(ctx context.Context) error) (time.Duration, error) {
		ctx, end := context.WithTimeout(t.Context(), long)
		defer end()
		began := time.Now()
		err := do(ctx)
		return time.Since(began), err
	}
	confirm := func(id string) func(context.Context) error {
		return func(ctx context.Context) error { return db.ConfirmRequest(ctx, purchase(id)) }
	}

	// No other server would take over: nothing is waited for.
	if long, err := within(5*time.Second, confirm("alone")); err != nil || long > time.Second {
		t.Errorf("without another server: %v after %v", err, long)
	}
	if err := db.StandbyHears(t.Context()); err != nil {
		t.Errorf("without another server: %v", err)
	}

	s.Set("synchronous_standby_names", "another") // which is not there
	const brief = 500 * time.Millisecond
	// It is waited for once PostgreSQL's checkpointer has read the setting too, a moment later: until then commits pass.
	for since := time.Now(); ; {
		if _, err := within(brief, db.StandbyHears); err != nil {
			break
		}
		if time.Since(since) > 10*time.Second {
			t.Fatal("the other server is not waited for")
		}
	}
	if _, err := within(brief, func(ctx context.Context) error { return db.RecordRequest(ctx, purchase("written")) }); err != nil {
		t.Errorf("PostgreSQL no longer has the trap this is for: %v", err)
	}
	if _, err := within(brief, confirm("late")); !postgres.Failed(err) || err.Error() != "The server that would take over did not confirm it in time." {
		t.Errorf("a row that ran out of time: %v", err)
	}
	if _, err := within(brief, db.StandbyHears); !postgres.Failed(err) {
		t.Errorf("a word that ran out of time: %v", err)
	}
	if there := s.SQL("SELECT string_agg(request_id, ' ' ORDER BY request_id) FROM order_request"); there != "alone late written" {
		t.Errorf("the rows here are %q", there)
	}
	// The prices are not held back.
	if long, err := within(5*time.Second, prices.StandbyHears); err != nil || long > time.Second {
		t.Errorf("the prices wait: %v after %v", err, long)
	}

	// The other server is struck off: what waits goes on.
	struck := make(chan struct{})
	time.AfterFunc(time.Second, func() {
		defer close(struck)
		s.Set("synchronous_standby_names", "")
	})
	defer func() { <-struck }() // the row may go on before the setting is answered, and the server must not end in between
	if long, err := within(10*time.Second, confirm("released")); err != nil || long < 900*time.Millisecond || long > 5*time.Second {
		t.Errorf("once struck off: %v after %v", err, long)
	}
}

// A server that begins anew after a crash of one of its processes cut every read that was under way, as one that was started again.
func TestAServerSaysWhetherItWentOnAllTheWhile(t *testing.T) {
	s := postgrestest.Start(t, nil)
	db := s.Database().Open(t, nil)
	first, err := db.Unbroken(t.Context())
	if again, wrong := db.Unbroken(t.Context()); err != nil || wrong != nil || first == "" || again != first {
		t.Fatalf("%q, then %q: %v, %v", first, again, err, wrong)
	}
	victim, err := strconv.Atoi(s.SQL("SELECT pid::text FROM pg_stat_activity WHERE backend_type = 'walwriter'"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(victim, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if now, err := db.Unbroken(t.Context()); err == nil && now != first {
			return
		} else if time.Now().After(end) {
			t.Fatalf("it says %q all the same: %v", now, err)
		}
	}
}

// A purchase that never left is not one whose answer is missing: no position of it may come.
func TestAPurchaseThatWasNotSentIsNotLookedFor(t *testing.T) {
	db := postgrestest.New(t).Open(t, nil)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	began, uic, amount, notSent, another := time.Now(), 90, 3.0, postgres.NotSent, "OtherError"
	for id, code := range map[string]*string{"unsent": &notSent, "lost": nil, "odd": &another} {
		if err := db.RecordRequest(t.Context(), postgres.OrderRequest{ID: id, RequestedAt: began, AnsweredAt: began, Operation: "place", Purpose: "open",
			Direction: "long", Instrument: postgres.Instrument{UIC: &uic}, Amount: &amount, Outcome: "error", ErrorCode: code}); err != nil {
			t.Fatal(err)
		}
	}
	found, err := db.UnansweredPurchases(t.Context(), began.Add(-time.Minute))
	if err != nil || len(found) != 2 || found[0].ID != "lost" || found[1].ID != "odd" {
		t.Errorf("looked for: %+v, %v", found, err)
	}
}

func TestTheTableOfWhatIsToBeSoldHoldsWhatItIsGiven(t *testing.T) {
	db := postgrestest.New(t).Open(t, nil)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 18, 14, 10, 0, 250000000, time.UTC)
	first := postgres.ToSell{PositionID: "5001", Direction: "long", Reason: "Performance (Stoploss (-7%) hit at -7.4%)", Since: at}
	second := postgres.ToSell{PositionID: "4999", Since: at.Add(time.Second)}
	later := first
	later.Reason, later.Since = "Explicit Close (End of day)", at.Add(time.Hour)
	for _, step := range []struct{ given, holds []postgres.ToSell }{
		{nil, nil},
		{[]postgres.ToSell{first}, []postgres.ToSell{first}},
		{[]postgres.ToSell{second, later}, []postgres.ToSell{first, second}}, // one that is there stays as it was decided
		{[]postgres.ToSell{second}, []postgres.ToSell{second}},
		{nil, nil},
	} {
		if err := db.ReplaceToSell(t.Context(), step.given); err != nil {
			t.Fatal(err)
		}
		found, err := db.ToSell(t.Context())
		if err != nil || len(found) != len(step.holds) {
			t.Fatalf("given %+v, it holds %+v, %v", step.given, found, err)
		}
		for i, one := range found {
			if one.Since = one.Since.UTC(); one != step.holds[i] {
				t.Errorf("given %+v, it holds %+v", step.given, found)
			}
		}
	}
}
