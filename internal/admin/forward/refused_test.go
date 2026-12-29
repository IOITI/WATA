package forward

import (
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/research/experiments"
)

// concluded gives a journal of two experiments, the first concluded with a candidate its later days can judge.
func concluded(t *testing.T) (*Checks, func(path, content string), []string) {
	t.Helper()
	checks, write := checking(t)
	now := func() time.Time { return time.Date(2026, 10, 22, 21, 0, 0, 0, time.UTC) }
	checks.Journal = experiments.Open(filepath.Join(checks.Runs.Folder, "_research", "experiments.jsonl"),
		filepath.Join(checks.Runs.Folder, "_research", "lockbox.json"), now)
	checks.Now, checks.Log = now, slog.New(slog.NewTextHandler(io.Discard, nil))
	var ids []string
	for _, title := range []string{"A", "B"} {
		opened, err := checks.Journal.New(experiments.Opening{Title: title, Hypothesis: "h", Family: title})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, opened.Text("experiment"))
	}
	var trades, days, curve []string
	for n := range 10 {
		day := fmt.Sprintf("2026-10-%02d", []int{5, 6, 7, 8, 9, 12, 13, 14, 15, 16}[n])
		for slot, result := range []float64{3.5 - float64(n%3), -1.2 + float64(n%2)} {
			trades = append(trades, fmt.Sprintf(`{"day": %q, "performance_percent": %v, "exit": {"filled_at": "%sT1%d:00:00Z"}}`, day, result, day, slot))
		}
		days = append(days, fmt.Sprintf(`{"day": %q, "status": "tested", "day_percent": 1, "trades": 2}`, day))
		curve = append(curve, fmt.Sprintf(`{"day": %q, "percent": 1}`, day))
	}
	run := "runs/" + candidate + "/"
	write(run+"status.json", `{"state": "done"}`)
	write(run+"request.json", `{"kind": "run", "from": "2026-10-05", "to": "2026-10-16", "experiment": "`+ids[0]+`"}`)
	write(run+"trades.json", "["+strings.Join(trades, ",")+"]")
	write(run+"days.json", "["+strings.Join(days, ",")+"]")
	write(run+"baseline.json", `{"repetitions": 4, "totals": [-10, -9, -8, -7], "trades": [20, 20, 20, 20]}`)
	write(run+"summary.json", `{"made_with": {"code": "x"}, "figures": {"trades": 20, "days": 10}, "days": {"tested": 10}, "curve": [`+strings.Join(curve, ",")+`]}`)
	if _, err := checks.Journal.RecordRun(ids[0], candidate, "run", 1, false, ""); err != nil {
		t.Fatal(err)
	}
	return checks, write, ids
}

func TestAForwardCheckIsRefusedInWords(t *testing.T) {
	checks, write, ids := concluded(t)
	refused := func(experiment, words string) {
		t.Helper()
		if _, err := checks.Start(t.Context(), experiment, candidate, nil); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("refused %v, want %q", err, words)
		}
	}
	refused(ids[0], "Only a concluded experiment")
	if _, err := checks.Journal.Conclude(ids[0], "kept", "n", candidate, nil); err != nil {
		t.Fatal(err)
	}
	write("_research/forward/checks.json", filler(MaxActive))
	refused(ids[0], "10 forward checks run already")
	write("_research/forward/checks.json", filler(0))
	if _, err := checks.Start(t.Context(), ids[0], candidate, nil); err != nil {
		t.Fatal(err)
	}
	refused(ids[0], "judged already")
}

// A run made from the candidate may have tested days past what any run of the family asked for.
func TestACheckStartsAfterTheCandidatesLastTestedDay(t *testing.T) {
	checks, write, ids := concluded(t)
	if _, err := checks.Journal.Conclude(ids[0], "kept", "n", candidate, nil); err != nil {
		t.Fatal(err)
	}
	var days []string
	for _, day := range []int{5, 6, 7, 8, 9, 12, 13, 14, 15, 16, 20} {
		days = append(days, fmt.Sprintf(`{"day": "2026-10-%02d", "status": "tested"}`, day))
	}
	write("runs/"+candidate+"/days.json", "["+strings.Join(days, ",")+"]")
	entry, err := checks.Start(t.Context(), ids[0], candidate, nil)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Get("start") != "2026-10-21" {
		t.Errorf("starts %v, the candidate having tested 2026-10-20", entry.Get("start"))
	}
}
