package front

import (
	"strings"
)

// read is what the front does with the answers to one GET.
type read struct {
	path string
	// not says why its answers are not compared; "" for those that are.
	not string
	// out are the fields left out of the comparison.
	out []field
}

// field is one left out: its way from the answer's top, the names apart by dots, "*" for any of them; and why. One that
// is near is still compared, two moments or two numbers of seconds being alike within a minute: what counts up to now.
type field struct {
	path, why string
	near      bool
}

// The reasons a read is not compared.
const (
	acting   = "the return of a sign-in, which acts"
	streams  = "a stream, not an answer"
	bytesOf  = "a file as it is kept, not an answer of the console's"
	services = "asks other services, which the console that only looks may not"
	outside  = "asks LuxAlgo or Anthropic, which the console that only looks may not"
	children = "makes what it answers with a program of its own the first time, which the console that only looks does not start"
	ofItself = "says what the running console holds in memory"
	ownWay   = "says who asks, and what waits for a restart of the running console"
	growing  = "a log, which grows as it is read, by these reads too"
)

// untilNow are the last gap of a recording that is still going on, which ends at the moment it is read.
func untilNow(gaps string) []field {
	const why = "a gap still open ends at the moment it is read"
	return []field{{path: gaps + ".*.end", why: why, near: true}, {path: gaps + ".*.seconds", why: why, near: true}}
}

// inLine is the place in the line of the runs that wait, which the console that makes the runs holds in memory.
func inLine(runs ...string) (places []field) {
	for _, run := range runs {
		places = append(places, field{path: run + "position", why: "the place in the line, held in memory by the console that makes the runs"})
	}
	return places
}

// toRestart is whether config.json was saved since the services started, which the control service says.
var toRestart = field{path: "restart_required", why: "asks the control service, which the console that only looks may not"}

// judged is when Edge Watch last judged: the Python's at its watcher's last turn, the console that only looks at the read.
var judged = []field{{path: "judged_at", why: "when the console that judges last did; one that only looks judges as it is read"}}

// reads are every GET of the console's API, in the one place that says what is compared. One that is not here is not
// asked of the Go console at all, and a test holds this list to the console's routes.
var reads = []read{
	{path: "/api/healthz"},
	{path: "/api/backtests", out: inLine("items.*.")},
	{path: "/api/backtests/paper", out: inLine("rules.*.next_report.", "live.next_report.")},
	{path: "/api/backtests/paper/live", out: inLine("next_report.")},
	{path: "/api/backtests/options"},
	{path: "/api/backtests/coverage"},
	{path: "/api/backtests/execution"},
	{path: "/api/backtests/research", out: []field{
		{path: "state", why: "a day being written is known by the console that writes it"},
		{path: "exporting", why: "as the state"},
	}},
	{path: "/api/backtests/remake"},
	{path: "/api/backtests/{run_id}", out: inLine("")},
	{path: "/api/backtests/{run_id}/days"},
	{path: "/api/backtests/{run_id}/signals"},
	{path: "/api/backtests/{run_id}/trades"},
	{path: "/api/backtests/{run_id}/days/{day}/indicator"},
	{path: "/api/backtests/{run_id}/breakdowns"},
	{path: "/api/backtests/{run_id}/edge"},
	{path: "/api/backtests/{run_id}/reconciliation"},
	{path: "/api/backtests/{run_id}/baseline"},
	{path: "/api/backtests/{run_id}/sweep"},
	{path: "/api/backtests/{run_id}/autopsy"},
	{path: "/api/backtests/{run_id}/decomposition"},
	{path: "/api/backtests/{run_id}/propfirms"},
	{path: "/api/backtests/{run_id}/projection"},
	{path: "/api/backtests/{run_id}/to-live"},
	{path: "/api/backtests/configurations"},
	{path: "/api/backtests/configurations/{config_id}", out: inLine("runs.*.")},
	{path: "/api/system/release", out: []field{
		{path: "situation.backtests_running", why: "the runs under way are known by the console that makes them"},
		{path: "situation.study_running", why: "as the runs"},
		{path: "situation.agent_requests", why: "as the runs"},
		{path: "held.admin1", why: "the admin is held back by the three above"},
	}},
	{path: "/api/system/disk"},
	{path: "/api/system/disk/cleanups", out: []field{
		{path: "items.*.why_not", why: "the runs and the studies under way are known by the console that makes them"},
		{path: "items.*.available", why: "as why not"},
	}},
	{path: "/api/system/saxo"},
	{path: "/api/agent/memory"},
	{path: "/api/agent/memory/history"},
	{path: "/api/agent/conversations"},
	{path: "/api/agent/conversations/{conversation_id}"},
	{path: "/api/agent/verdicts"},
	{path: "/api/agent/artefacts"},
	{path: "/api/agent/routines"},
	{path: "/api/agent/routines/templates"},
	{path: "/api/agent/queue"},
	{path: "/api/market-days", out: []field{{path: "assets.*.pending", why: "the sessions left to work out are counted by the console that does it"}}},
	{path: "/api/market-days/today"},
	{path: "/api/market-days/settings"},
	{path: "/api/market-days/calibration"},
	{path: "/api/market-days/notes"},
	{path: "/api/market-days/days/{day}"},
	{path: "/api/market-days/days/{day}/alike"},
	{path: "/api/edge-watch", out: judged},
	{path: "/api/edge-watch/{owner}", out: judged},
	{path: "/api/ta/rules"},
	{path: "/api/ta/rules/{rule_id}"},
	{path: "/api/ta/rules/{rule_id}/comparison"},
	{path: "/api/ta/rules/{rule_id}/history"},
	{path: "/api/ta/rules/{rule_id}/days/{day}/indicator"},
	{path: "/api/ta/rules/{rule_id}/live-check"},
	{path: "/api/ta/rules/{rule_id}/live-check/days/{day}"},
	{path: "/api/ta/rules/{rule_id}/live-check/candidates"},
	{path: "/api/ta/history"},
	{path: "/api/ta/scripts"},
	{path: "/api/ta/scripts/{script_id}"},
	{path: "/api/ta/scripts/{script_id}/how-it-works"},
	{path: "/api/ta/scripts/{script_id}/how-it-works/history"},
	{path: "/api/ta/scripts/{script_id}/versions/{number}"},
	{path: "/api/ta/rule-checks", out: []field{{path: "state", why: "what the console that runs the run tests is at, held in its memory"}}},
	{path: "/api/ta/libraries/{name}"},
	{path: "/api/ta/workspaces/{key}"},
	{path: "/api/ta/signals"},
	{path: "/api/ta/engine"},
	{path: "/api/ta/monitor"},
	{path: "/api/ta/monitor/now"},
	{path: "/api/execution-timing"},
	{path: "/api/audit"},
	{path: "/api/data/providers"},
	{path: "/api/data/providers/{provider}", out: append(untilNow("gaps_today"), toRestart)},
	{path: "/api/data/providers/saxo/config"},
	{path: "/api/data/providers/capital/config"},
	{path: "/api/data/providers/saxo/availability"},
	{path: "/api/data/providers/dukascopy/instruments"},
	{path: "/api/data/providers/dukascopy/coverage"},
	{path: "/api/data/assets"},
	{path: "/api/data/assets/{provider}/{key}"},
	{path: "/api/data/assets/{provider}/{key}/bars"},
	{path: "/api/data/assets/{provider}/{key}/range-bars"},
	{path: "/api/data/assets/{provider}/{key}/context", out: untilNow("gaps")},
	{path: "/api/data/assets/{provider}/{key}/statistics"},
	{path: "/api/data/assets/{provider}/{key}/volume"},
	{path: "/api/research/experiments"},
	{path: "/api/research/forward"},
	{path: "/api/research/forward/{check_id}"},
	{path: "/api/luxalgo/known"},
	{path: "/api/config", out: []field{toRestart}},
	{path: "/api/config/catalog"},
	{path: "/api/config/history"},
	{path: "/api/config/backups"},
	{path: "/api/config/backups/{name}"},
	{path: "/api/overview"},
	{path: "/api/market-calendar"},
	{path: "/api/positions"},
	{path: "/api/positions/{position_id}"},
	{path: "/api/positions/{position_id}/chart"},
	{path: "/api/signals/{ref}"},
	{path: "/api/orders"},
	{path: "/api/execution"},
	{path: "/api/journal"},
	{path: "/api/exits"},
	{path: "/api/report"},
	{path: "/api/performance"},
	{path: "/api/credentials"},
	{path: "/api/saxo/callback", not: acting},
	{path: "/api/luxalgo/callback", not: acting},
	{path: "/api/events", not: streams},
	{path: "/api/data/assets/{provider}/{key}/live", not: streams},
	{path: "/api/agent/conversations/{conversation_id}/stream", not: streams},
	{path: "/api/ta/scripts/{script_id}/picture", not: bytesOf},
	{path: "/api/ta/scripts/{script_id}/source.pine", not: bytesOf},
	{path: "/api/agent/conversations/{conversation_id}/files/{file_id}", not: bytesOf},
	{path: "/api/system/health", not: services},
	{path: "/api/system/services", not: services},
	{path: "/api/signals", not: services},
	{path: "/api/watchlist", not: services},
	{path: "/api/ta/rules/{rule_id}/protections", not: services},
	{path: "/api/luxalgo/status", not: outside},
	{path: "/api/luxalgo/families", not: outside},
	{path: "/api/luxalgo/indicators", not: outside},
	{path: "/api/luxalgo/search", not: outside},
	{path: "/api/luxalgo/indicators/{slug}", not: outside},
	{path: "/api/luxalgo/indicators/{slug}/source", not: outside},
	{path: "/api/luxalgo/concepts/{slug}", not: outside},
	{path: "/api/agent/context", not: outside},
	{path: "/api/agent/conversations/{conversation_id}/context", not: outside},
	{path: "/api/ta/scripts/{script_id}/versions/{number}/rule-check", not: children},
	{path: "/api/ta/rules/{rule_id}/rule-check", not: children},
	{path: "/api/luxalgo/indicators/{slug}/rule-check", not: children},
	{path: "/api/agent", not: ofItself},
	{path: "/api/mcp", not: ofItself},
	{path: "/api/luxalgo/compat", not: ofItself},
	{path: "/api/backtests/turbo-model", not: ofItself},
	{path: "/api/session", not: ownWay},
	{path: "/api/logs", not: growing},
	{path: "/api/logs/{service}", not: growing},
}

// match is the read a path is, the one that names the most of it; false for a path no read has.
func match(path string) (read, bool) {
	asked := strings.Split(path, "/")
	var found read
	best := -1
	for _, one := range reads {
		if named, is := fits(strings.Split(one.path, "/"), asked); is && named > best {
			found, best = one, named
		}
	}
	return found, best >= 0
}

// fits says whether a path's parts are those of a pattern, and how many of them it names.
func fits(pattern, asked []string) (named int, is bool) {
	for i, part := range pattern {
		rest := strings.HasSuffix(part, ":path}")
		switch {
		case i >= len(asked):
			return 0, false
		case rest:
			return named, true
		case strings.HasPrefix(part, "{"):
			if asked[i] == "" {
				return 0, false
			}
		case part != asked[i]:
			return 0, false
		default:
			named++
		}
	}
	return named, len(pattern) == len(asked)
}
