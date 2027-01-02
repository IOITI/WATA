package backtests

import (
	"fmt"
	"math"
	"strings"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// seen is what the machine said of its memory as a run ended, false where it cannot say.
type seen struct {
	memory      process.Usage
	inContainer bool
	kills       int // how many programs the kernel stopped for memory while the run was made
	counted     bool
}

// failureOf is what is known of a run that ended badly: how, where it was, and the memory then.
func failureOf(exit process.Exit, progress *pyjson.Object, then seen) *pyjson.Object {
	found := pyjson.Obj("exit", int(exit), "said", exit.Said())
	for _, name := range []string{"phase", "day", "done", "total", "engine_day", "bars", "runner_peak_mb"} {
		if value := progress.Get(name); value != nil {
			found.Set(name, value)
		}
	}
	if then.inContainer {
		found.Set("memory_mb", pyjson.Obj("used", megabytes(then.memory.Used), "limit", megabytes(then.memory.Limit)))
	}
	if then.counted {
		found.Set("oom_kills", max(0, then.kills))
	}
	return found
}

func megabytes(bytes int64) int64 { return int64(math.RoundToEven(float64(bytes) / (1 << 20))) }

// doing is what a run was at, by the phase its progress says.
var doing = map[string]string{
	"signals": "running its script", "days": "trading its days", "report": "writing its report",
}

// failureSentence is a run's failure in a sentence, for its error.
func failureSentence(failure *pyjson.Object) string {
	exit, _ := pyjson.Whole(failure.Get("exit"))
	said := []string{"The backtest " + failure.Text("said")}
	if exit < 0 {
		said[0] = "The backtest was " + failure.Text("said")
	}
	phase, day := pytext.Str(failure.Get("phase")), failure.Get("day")
	if pyjson.Truthy(failure.Get("phase")) {
		at, known := doing[phase]
		if !known {
			at = phase
		}
		where := "while " + at
		if total := failure.Get("total"); pyjson.Truthy(total) {
			done := failure.Get("done")
			if done == nil {
				done = int64(0)
			}
			where += fmt.Sprintf(" (%s of %s", pytext.Str(done), pytext.Str(total))
			if pyjson.Truthy(day) {
				where += ", " + pytext.Str(day)
			}
			where += ")"
		}
		said = append(said, where)
	}
	if from := failure.Get("engine_day"); pyjson.Truthy(from) && phase == "signals" {
		engine := "on the engine day from " + pytext.Str(from)
		if bars, is := pyjson.Whole(failure.Get("bars")); is {
			engine += ", " + pynum.GroupedInt(bars) + " bars"
		}
		if peak, is := pyjson.Number(failure.Get("runner_peak_mb")); is {
			engine += ", the runner having held " + pynum.Grouped(peak, 0) + " MB at most"
		}
		said = append(said, engine)
	}
	if memory := failure.In("memory_mb"); memory.Len() > 0 {
		used, _ := pyjson.Whole(memory.Get("used"))
		limit, _ := pyjson.Whole(memory.Get("limit"))
		said = append(said, fmt.Sprintf("the admin used %s of its %s MB then", pynum.GroupedInt(used), pynum.GroupedInt(limit)))
	}
	if kills, _ := pyjson.Whole(failure.Get("oom_kills")); kills > 0 {
		said = append(said, "the kernel's OOM killer stopped "+counted.Of(kills, "process", "processes")+" during the run")
	}
	return strings.Join(said, ", ") + "."
}
