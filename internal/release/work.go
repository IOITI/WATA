package release

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/plain"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The waits are those of the console's own restarts.
const (
	runningWithin = 3 * time.Minute
	readyWithin   = 3 * time.Minute
	steadyFor     = 15 * time.Second // running so long without a restart is staying up
	lookEvery     = 2 * time.Second
)

// untilRunning waits for a container to stay up on a start of its own, and gives that start: no moment at all when it does
// not, and why.
func (h *host) untilRunning(ctx context.Context, container, previous string) (time.Time, string, error) {
	deadline := h.clock.now().Add(runningWithin)
	detail, steady, since := "not running yet", "", time.Time{}
	for h.clock.now().Before(deadline) {
		found, err := h.docker.container(ctx, container)
		if err != nil {
			return time.Time{}, "", err
		}
		state := found.In("State")
		started := state.Text("StartedAt")
		if pyjson.Truthy(state.Get("Running")) && !pyjson.Truthy(state.Get("Restarting")) && started != "" && started != previous {
			if started != steady {
				steady, since = started, h.clock.now()
			} else if h.clock.now().Sub(since) >= steadyFor {
				at, _ := deploy.Moment(started)
				return at, "running", nil
			}
			detail = "running"
		} else {
			steady, detail = "", "absent"
			if status := state.Get("Status"); pyjson.Truthy(status) {
				detail = pytext.Str(status)
			}
			if detail == "exited" {
				detail += ", exit code " + pytext.Str(state.Get("ExitCode"))
			}
		}
		if err := h.clock.wait(ctx, lookEvery); err != nil {
			return time.Time{}, "", err
		}
	}
	return time.Time{}, fmt.Sprintf("did not stay up within %.0f s (%s)", runningWithin.Seconds(), detail), nil
}

// untilReady waits for a container that runs to be seen at work, and says how it was, or what was still missing.
func (h *host) untilReady(ctx context.Context, m *move, started time.Time, before string) (bool, string, error) {
	deadline, detail := h.clock.now().Add(readyWithin), "not checked"
	for h.clock.now().Before(deadline) {
		ready, said, err := h.atWork(ctx, m, started, before)
		switch {
		case isRefusal(err):
			ready, said = false, err.Error()
		case err != nil:
			return false, "", err
		}
		if detail = said; ready {
			return true, detail, nil
		}
		if err := h.clock.wait(ctx, lookEvery); err != nil {
			return false, "", err
		}
	}
	return false, detail, nil
}

// atWork says whether a container that runs since a moment does its service's work, by what the console's restarts look at,
// read from here: a heartbeat, a consumer of a queue, an answer, a row, a line of its log.
func (h *host) atWork(ctx context.Context, m *move, started time.Time, before string) (bool, string, error) {
	if waits, err := h.onlyWaits(m.role); err != nil || waits {
		return waits, "waiting for this server to lead", err
	}
	switch m.role {
	case "trader", "position_monitor":
		beats, err := h.since(ctx, started, "started_at", "service_heartbeat WHERE service = '"+m.role+"'")
		if err != nil || !beats {
			return false, "no heartbeat of its new start yet", err
		}
		if m.role == "position_monitor" {
			if consumes, err := h.docker.consumes(ctx, "trading-ops"); err != nil || !consumes {
				return false, "no consumer on trading-ops yet", err
			}
		}
		return true, "beating again", nil
	case "telegram":
		if consumes, err := h.docker.consumes(ctx, "telegram_channel"); err != nil || !consumes {
			return false, "no consumer on telegram_channel yet", err
		}
		return true, "consuming telegram_channel", nil
	case "web_server":
		return h.docker.answers(ctx, m.container, "http://127.0.0.1:80/latest-signals")
	case "watchlist_manager":
		settings, err := h.tradingSettings("watchlist_manager")
		if err != nil {
			return false, "", err
		}
		if settings.Get("enabled") == false {
			return true, "running; not used by the trader (disabled in the configuration)", nil
		}
		return h.docker.answers(ctx, m.container, "http://127.0.0.1:8081/healthz")
	case "scheduler":
		if line := h.schedulerLine(); strings.Contains(line, schedulerRuns) && line != before {
			return true, "running (from its log)", nil
		}
		return false, "no line of its new start in its log yet", nil
	case "price_recorder":
		settings, err := h.tradingSettings("price_recorder")
		if err != nil {
			return false, "", err
		}
		if !pyjson.Truthy(settings.Get("enabled")) {
			return true, "running; switched off in the configuration", nil
		}
		if records, err := h.since(ctx, started, "ts", "price_recorder_coverage"); err != nil || !records {
			return false, "no bar bucket recorded since its start yet", err
		}
		return true, "recording", nil
	case "capital_feed", "ta_engine":
		if written, err := h.since(ctx, started, "started_at", m.role+"_state"); err != nil || !written {
			return false, "no state written since its start yet", err
		}
		return true, "its state written since its start", nil
	case "admin":
		return h.docker.answers(ctx, m.container, "http://127.0.0.1:8082/")
	case "service_control":
		return h.docker.answers(ctx, m.container, "http://127.0.0.1:8090/services")
	}
	return true, "running", nil
}

// since says whether the newest moment of a column is at a container's start or after it.
func (h *host) since(ctx context.Context, started time.Time, column, table string) (bool, error) {
	answer, known, err := h.docker.psql(ctx, "SELECT extract(epoch FROM max("+column+")) FROM "+table)
	newest, wrong := strconv.ParseFloat(answer, 64)
	return known && wrong == nil && newest >= pytime.Timestamp(started), err
}

// tradingSettings are a service's in the configuration as it is now (trade.config).
func (h *host) tradingSettings(service string) (*pyjson.Object, error) {
	settings, err := objectIn(h.at.config(), true)
	for _, key := range []string{"trade", "config", service} {
		if err == nil {
			settings, err = deploy.Part(settings, key)
		}
	}
	return settings, err
}

const (
	schedulerRuns = "WATA scheduler is running"
	logTail       = 1 << 20
)

// schedulerLine is the last line of the scheduler's log that says it started, runs or stopped, "" when there is none.
func (h *host) schedulerLine() string {
	log, err := plain.Open(filepath.Join(h.at.base, "var", "log", "wata-scheduler", "wata-scheduler.log"), false)
	if err != nil {
		return ""
	}
	defer log.Close() //nolint:errcheck // read only
	size, err := log.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = log.Seek(max(size-logTail, 0), io.SeekStart)
	}
	if err != nil {
		return ""
	}
	data, err := io.ReadAll(log)
	if err != nil {
		return ""
	}
	for _, line := range slices.Backward(pytext.SplitLines(pytext.Decode(data))) {
		for _, said := range []string{schedulerRuns, "Started wata-scheduler application", "WATA scheduler stopped"} {
			if strings.Contains(line, said) {
				return line
			}
		}
	}
	return ""
}
