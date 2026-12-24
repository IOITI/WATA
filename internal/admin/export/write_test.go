package export

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pytime"
)

// rows stands for the database: a header and a row for each table asked, but those missing, and a refusal where told.
type rows struct {
	asked   []string
	missing string
	refused string
	then    func() // done at each table
}

func (r *rows) CopyCSV(_ context.Context, w io.Writer, query string, within time.Duration) (bool, error) {
	r.asked = append(r.asked, query)
	if r.then != nil {
		r.then()
	}
	if r.refused != "" && strings.Contains(query, "FROM "+r.refused) {
		return false, errors.New("the database went away")
	}
	if within != 15*time.Minute {
		return false, errors.New("not a quarter of an hour")
	}
	if r.missing != "" && strings.Contains(query, "FROM "+r.missing) {
		return false, nil
	}
	_, err := io.WriteString(w, "a,b\n1,2\n")
	return true, err
}

func made(t *testing.T, db *rows, at time.Time) *Export {
	t.Helper()
	folder := t.TempDir()
	put(t, filepath.Join(folder, "config.json"), `{"trade":{"config":{"general":{"timezone":"Europe/Paris"}},"rules":[
		{"rule_type":"market_hours","rule_config":{"trading_start_hour":8,"trading_end_hour":22}}]}}`)
	return &Export{Prices: folder, ConfigPath: filepath.Join(folder, "config.json"), Version: "1.2.3", DB: db,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return at }}
}

func unpacked(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	read, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	if read.Name != "" || !read.ModTime.IsZero() {
		t.Error("a name or a time in the header", read.Name, read.ModTime)
	}
	text, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

var night = time.Date(2026, 10, 20, 23, 30, 0, 0, time.UTC)

func TestADayIsWrittenWholeForItsLocalHours(t *testing.T) {
	db := &rows{missing: "price_volume"}
	export := made(t, db, night)
	day := pytime.DateOf(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC))
	manifest, err := export.Write(t.Context(), day)
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"price_instrument":        "SELECT * FROM price_instrument",
		"price_bar_10s":           "SELECT * FROM price_bar_10s WHERE ts >= '2026-10-18 22:00:00+00' AND ts < '2026-10-19 22:00:00+00'",
		"account_balance_history": "SELECT * FROM account_balance_history WHERE date_day = '2026-10-19'",
	} {
		if !slices.Contains(db.asked, want) {
			t.Error(query, db.asked)
		}
	}
	for _, query := range db.asked {
		if strings.Contains(query, "order_request") && (strings.Contains(query, "body") || strings.Contains(query, "*")) {
			t.Error("a body would leave", query)
		}
		for _, table := range []string{"token", "trade_risk_state", "position_live_value", "ta_engine_tick", "ta_rule_run", "credential"} {
			if strings.Contains(query, "FROM "+table) || strings.Contains(query, "mcp_token") {
				t.Error("never exported", query)
			}
		}
	}
	folder := filepath.Join(export.daysRoot(), "2026-10-19")
	if got := unpacked(t, filepath.Join(folder, "price_bar_10s.csv.gz")); got != "a,b\n1,2\n" {
		t.Errorf("%q", got)
	}
	if _, err := os.Stat(filepath.Join(folder, "price_volume.csv.gz")); !errors.Is(err, os.ErrNotExist) {
		t.Error("a file for a table that is not made", err)
	}
	said := manifest.In("tables")
	if written(said.In("price_volume")) != `{"present": false}` || said.In("price_bar_10s").Get("lines") != 1 {
		t.Error(written(said))
	}
	first, err := os.ReadFile(filepath.Join(folder, "price_bar_10s.csv.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := export.Write(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	if again, err := os.ReadFile(filepath.Join(folder, "price_bar_10s.csv.gz")); err != nil || string(again) != string(first) {
		t.Error("the same rows gave other bytes", err)
	}
}

func TestADayThatFailsLeavesNothingAndIsSaid(t *testing.T) {
	db := &rows{refused: "ta_signal"}
	export := made(t, db, night)
	enabled, keep := true, int64(2)
	if _, err := export.Update(&enabled, &keep); err != nil {
		t.Fatal(err)
	}
	if state := export.Once(t.Context()); state != "due" {
		t.Fatal(state)
	}
	if entries, err := os.ReadDir(export.daysRoot()); err != nil || len(entries) != 0 {
		t.Error("left", entries, err)
	}
	status := export.Status()
	if status.Get("error") != "2026-10-19: the database went away" || status.Get("state") != "due" {
		t.Error(written(status))
	}
	db.refused = ""
	db.then = func() {
		if now := export.Status(); now.Get("state") != "exporting" || now.Get("exporting") == nil {
			t.Error("not said as it goes", written(now))
		}
	}
	if state := export.Once(t.Context()); state != "up_to_date" {
		t.Fatal(state)
	}
	status = export.Status()
	if status.Get("error") != nil || status.Get("days") != 2 || status.Get("first") != "2026-10-19" || status.Get("last") != "2026-10-20" {
		t.Error(written(status))
	}
	if size, _ := status.Get("bytes").(int64); size <= 0 {
		t.Error(written(status))
	}
}

func TestNothingIsWrittenWhileTheMarketIsOpenNorOnceStopped(t *testing.T) {
	db := &rows{}
	export := made(t, db, time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC))
	if state := export.Once(t.Context()); state != "off" || len(db.asked) != 0 {
		t.Fatal(state)
	}
	enabled := true
	if _, err := export.Update(&enabled, nil); err != nil {
		t.Fatal(err)
	}
	if state := export.Once(t.Context()); state != "waiting_for_close" || len(db.asked) != 0 {
		t.Fatal(state, db.asked)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	ended := make(chan struct{})
	go func() { export.Keep(ctx); close(ended) }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("kept on")
	}
}

func TestWhatIsAskedOfTheDatabaseForADay(t *testing.T) {
	db := &rows{}
	export := made(t, db, night)
	day := pytime.DateOf(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC))
	if _, err := export.Write(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	during := func(moment string) string {
		return " WHERE " + moment + " >= '2026-10-18 22:00:00+00' AND " + moment + " < '2026-10-19 22:00:00+00'"
	}
	want := []string{
		"SELECT * FROM price_instrument",
		"SELECT * FROM price_bar_10s" + during("ts"),
		"SELECT * FROM price_recorder_coverage" + during("ts"),
		"SELECT * FROM price_volume" + during("ts"),
		"SELECT * FROM capital_instrument",
		"SELECT * FROM capital_bar_10s" + during("ts"),
		"SELECT * FROM capital_coverage" + during("ts"),
		"SELECT * FROM signal_journal" + during("COALESCE(received_timestamp, decided_at, signal_timestamp)"),
		"SELECT * FROM ta_signal" + during("COALESCE(raised_at, bar_closed_at)"),
		"SELECT * FROM turbo_data_position" + during("execution_time_open"),
		"SELECT * FROM position_worst" + during("updated_at"),
		"SELECT * FROM turbo_data_order" + during("order_time"),
		"SELECT * FROM order_execution" + during("sent_at"),
		"SELECT request_id, requested_at, answered_at, recorded_by, operation, purpose, position_id, signal_uuid, action, reason, " +
			"instrument_uic, asset_type, instrument_name, instrument_symbol, instrument_currency, buy_sell, amount, order_type, " +
			"price_seen, outcome, order_id, http_status, error_code, error_message FROM order_request" + during("requested_at"),
		"SELECT * FROM account_balance_history WHERE date_day = '2026-10-19'",
	}
	if !slices.Equal(db.asked, want) {
		t.Error(strings.Join(db.asked, "\n"))
	}
}

func TestWhatAnExportThatWasCutLeftGoesAndTheOldestKeptStays(t *testing.T) {
	export := made(t, &rows{}, night)
	enabled, keep := true, int64(3)
	if _, err := export.Update(&enabled, &keep); err != nil {
		t.Fatal(err)
	}
	// Today is 21 October in Paris: the three days kept begin on the 18th.
	for _, path := range []string{"2026-10-17/manifest.json", "2026-10-18/manifest.json", "2026-10-19.part/stale.csv.gz"} {
		put(t, filepath.Join(export.daysRoot(), path), "{}")
	}
	export.note(func() { day := pytime.DateOf(night); export.exporting = &day })
	export.prune(export.now())
	left := func() (names []string) {
		entries, err := os.ReadDir(export.daysRoot())
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		return names
	}
	if got := left(); !slices.Equal(got, []string{"2026-10-18", "2026-10-19.part"}) {
		t.Error("while a day is written", got)
	}
	export.note(func() { export.exporting = nil })
	day := pytime.DateOf(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC))
	if _, err := export.Write(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(export.daysRoot(), "2026-10-19", "stale.csv.gz")); !errors.Is(err, os.ErrNotExist) {
		t.Error("what was left of a cut export is in the day", err)
	}
	put(t, filepath.Join(export.daysRoot(), "2026-10-16.part", "stale.csv.gz"), "{}")
	export.Once(t.Context())
	if got := left(); slices.Contains(got, "2026-10-16.part") {
		t.Error(got)
	}
	if err := os.MkdirAll(filepath.Join(export.daysRoot(), "2026-10-15", "manifest.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := export.Status().Get("first"); got != "2026-10-18" {
		t.Error("a folder was taken for a manifest", got)
	}
}

func TestTheHourTheMarketClosesIsClosed(t *testing.T) {
	export := made(t, &rows{}, night)
	// 22:00 in Paris on a Tuesday, the hour the market closes, and the one before it.
	for at, open := range map[time.Time]bool{
		time.Date(2026, 10, 20, 20, 0, 0, 0, time.UTC): false, time.Date(2026, 10, 20, 19, 59, 0, 0, time.UTC): true,
		time.Date(2026, 10, 20, 6, 0, 0, 0, time.UTC): true, time.Date(2026, 10, 20, 5, 59, 0, 0, time.UTC): false,
		time.Date(2026, 10, 24, 10, 0, 0, 0, time.UTC): false,
	} {
		if export.marketOpen(at) != open {
			t.Error(at, !open)
		}
	}
}
