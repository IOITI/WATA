package health

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/services"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

const configPath = "../../../tests/test_config.json"

// alone is a WATA where nothing answers.
func alone(t *testing.T) (*Health, *config.Config) {
	t.Helper()
	file, err := jsonfile.Object(configPath)
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.New(file)
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("trade.config.signal_polling", pyjson.Obj("service_url", "http://127.0.0.1:1"))
	c.Lay("trade.config.watchlist_manager", pyjson.Obj("service_url", "http://127.0.0.1:1"))
	c.Lay("rabbitmq.hostname", "nowhere.invalid")
	silent := slog.New(slog.DiscardHandler)
	db, err := postgres.Open("postgresql://wata:wata@127.0.0.1:1/wata", postgres.Options{Max: 1}, silent)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	others := services.New(c, func(context.Context) (string, error) { return "token", nil }, silent)
	t.Cleanup(others.Close)
	return &Health{
		Version: "1.2.3", ConfigPath: configPath, Zone: time.UTC, Logs: logs.Folder(t.TempDir()), Services: others, Database: Database{db},
		LiveIndices: func() []string { return nil }, Login: func(context.Context) (Login, error) { return Login{}, errors.New("no table") },
		Recorder: AtRecorder(func() (bool, func(time.Time) bool, error) { return false, nil, nil }, Database{db}),
		Feed:     AtFeed(func() (bool, error) { return true, nil }, Database{db}),
		Engine:   AtEngine(func() (bool, error) { return false, errors.New("no such level") }, Database{db}, nil),
		News:     AtNews(c, time.UTC), Days: AtDays(time.UTC), Backups: AtBackups(t.TempDir(), time.UTC),
	}, c
}

func said(entries []Entry) string {
	var lines []string
	for _, entry := range entries {
		lines = append(lines, entry.ID+" "+string(entry.Status)+" "+entry.Detail)
	}
	return strings.Join(lines, "\n")
}

func TestNothingAnswers(t *testing.T) {
	h, _ := alone(t)
	report := h.Look(t.Context())
	days, _ := h.Days(t.Context())
	lines := strings.Split(said(report.Entries), "\n")
	for i, want := range []string{
		"saxo unknown Token status unreadable: no table",
		"web_server down web_server: All connection attempts failed",
		"trader unknown No start line in its current log file",
		"scheduler unknown No start line in its current log file",
		"position_monitor unknown RabbitMQ is unreachable",
		"telegram unknown RabbitMQ is unreachable",
		"watchlist_manager down watchlist_manager: All connection attempts failed",
		"capital_feed unknown The database is unavailable",
		"ta_engine down Invalid configuration: no such level",
		"market_calendar " + string(days.Status) + " " + days.Detail,
		"postgres down ",
		"backups unknown No dump made yet: the first comes at 02:17 UTC",
		"rabbitmq down rabbitmq: ",
	} {
		if i >= len(lines) || !strings.HasPrefix(lines[i], want) {
			t.Fatalf("said\n%s\nwanted in place %d\n%s", strings.Join(lines, "\n"), i, want)
		}
	}
	shown, err := h.Object(report)
	if err != nil || report.Overall() != Down || len(shown.Get("queues").([]*pyjson.Object)) != 0 || shown.Get("version") != "1.2.3" {
		t.Errorf("shown as %v, %v", shown, err)
	}
	if (&Report{Entries: []Entry{{Status: Unknown}, {Status: Warning}, {Status: OK}}}).Overall() != Warning || (&Report{}).Overall() != OK {
		t.Error("the worst of the entries is not what counts")
	}
}

func TestWhatTheServicesWriteOfThemselves(t *testing.T) {
	h, _ := alone(t)
	schema := postgrestest.New(t)
	db := schema.Open(t, nil)
	h.Database = Database{db}
	h.Feed = AtFeed(func() (bool, error) { return true, nil }, h.Database)
	h.Engine = AtEngine(func() (bool, error) { return true, nil }, h.Database, func(context.Context) string { return "" })
	h.Recorder = AtRecorder(func() (bool, func(time.Time) bool, error) { return true, func(time.Time) bool { return true }, nil }, h.Database)
	is := func(want ...string) {
		t.Helper()
		all := said(h.Look(t.Context()).Entries)
		for _, line := range want {
			if !strings.Contains("\n"+all+"\n", "\n"+line+"\n") {
				t.Errorf("said\n%s\nwithout\n%s", all, line)
			}
		}
	}
	is("postgres ok Answering queries", "price_recorder down Nothing recorded yet", `capital_feed down Never started: add "capital" to COMPOSE_PROFILES in .env and start it`,
		`ta_engine down Never started: add "ta" to COMPOSE_PROFILES in .env and start it`, "trader unknown No start line in its current log file")

	connection := schema.Connect(t)
	if _, err := connection.Exec(t.Context(), `
		CREATE TABLE service_heartbeat (service text, beat_at timestamptz, figures jsonb);
		INSERT INTO service_heartbeat VALUES ('trader', now(), '{"last_signal_at": "2026-11-26T14:30:00Z"}'), ('position_monitor', now(), '{"stream_connected": true}');
		CREATE TABLE price_recorder_coverage (ts timestamptz, bars int);
		INSERT INTO price_recorder_coverage VALUES (now(), 12), (now() - interval '1 hour', 3);
		CREATE TABLE capital_feed_state (id int, updated_at timestamptz, state text, detail text, figures jsonb);
		INSERT INTO capital_feed_state VALUES (1, now(), 'disabled', NULL, NULL);
		CREATE TABLE ta_engine_state (id int, updated_at timestamptz, state text, detail text, figures jsonb);
		INSERT INTO ta_engine_state VALUES (1, now(), 'running', '2 rules on', '{}');`); err != nil {
		t.Fatal(err)
	}
	is("trader ok Polling the web server, last signal 14:30", "position_monitor ok Streaming, no position at Saxo", "price_recorder ok Recording 12 instruments",
		"capital_feed warning Switched on in the configuration: it starts at its next start", "ta_engine ok 2 rules on")
	h.Engine = AtEngine(func() (bool, error) { return true, nil }, h.Database, func(context.Context) string { return "Ticks are late" })
	is("ta_engine warning Ticks are late")
}

func TestTheServicesKnownByTheirLogs(t *testing.T) {
	h, _ := alone(t)
	folder := string(h.Logs)
	for file, line := range map[string]string{
		"wata-trader-async": "2026-11-26 14:30:00,123 - INFO - src.trader - Starting WATA Async Trader", "wata-scheduler": "2026-11-26 14:31:00,123 - INFO - s - WATA scheduler stopped",
	} {
		if err := errors.Join(os.Mkdir(filepath.Join(folder, file), 0o700), os.WriteFile(filepath.Join(folder, file, file+".log"), []byte(line+"\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	want := "trader warning Starting since 2026-11-26 14:30:00 (from its log)\nscheduler down Stopped 2026-11-26 14:31:00 (from its log)"
	if got := said(h.byTheirLogs()); got != want {
		t.Errorf("said\n%s\nwanted\n%s", got, want)
	}
	if err := os.WriteFile(filepath.Join(folder, "wata-scheduler", "wata-scheduler.log"), []byte("2026-11-26 14:32:00 - INFO - s - WATA scheduler is running\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.byTheirLogs()[1].Detail; got != "Started 2026-11-26 14:32:00 (from its log)" {
		t.Errorf("said %s", got)
	}
}

func TestADumpThatCannotBeRead(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "last.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if entry, _ := AtBackups(folder, time.UTC)(t.Context()); entry.Status != Warning || entry.Detail != "Its last report cannot be read" {
		t.Errorf("said %v", entry)
	}
}
