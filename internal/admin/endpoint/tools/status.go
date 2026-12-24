package tools

// status, where things stand, the first call of a session; and job_wait, the answer of a tool whose work outlasted its
// call.

import (
	"context"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// The days looked back at for the turbos the recorder kept.
	recordedLookback = 30
	// An apply said to run whose status says nothing new for that long is over, its command ended without a word.
	silentApply = time.Hour
)

// Exported is where the research export stands.
type Exported interface{ Status() *pyjson.Object }

// release is what each container runs and what waits for the newest release, in short, as watadeploy says it: read here,
// never applied. Nil while it says nothing.
func (r *Research) release() any {
	if r.ReleaseStatus == "" {
		return nil
	}
	status, err := jsonfile.Object(r.ReleaseStatus)
	if err != nil || status.Len() == 0 {
		return nil
	}
	containers, waiting := &pyjson.Object{}, []string{}
	for _, entry := range objectsOf(status.Get("containers")) {
		name := entry.Get("container")
		if version := entry.Get("version"); pyjson.Truthy(version) {
			containers.Set(pytext.Str(name), version)
		}
		if kind := entry.Get("kind"); (kind == "change" || kind == "optional") && pyjson.Truthy(name) {
			if said := pytext.Str(name); !slices.Contains(waiting, said) {
				waiting = append(waiting, said)
			}
		}
	}
	slices.Sort(waiting)
	applying := false
	if under := status.In("applying"); under != nil && !pyjson.Truthy(under.Get("done")) {
		at, is := status.Get("at").(string)
		silent := is && at < r.Now().UTC().Add(-silentApply).Format("2006-01-02T15:04:05+00:00")
		applying = !silent && under.Len() > 0
	}
	return pyjson.Obj("newest", status.Get("newest"), "containers", containers, "waiting", waiting, "applying", applying)
}

// data is what there is to work on, in a few figures: the days recorded lately, the feeds, the long history.
func (r *Research) dataAtHand(ctx context.Context) (*pyjson.Object, error) {
	today := pytime.DateOf(r.Now().In(r.Zone))
	found := &pyjson.Object{}
	recorded := func() error {
		if r.Records == nil {
			return nil
		}
		listened, err := r.Records.Listened(ctx, today.Add(-recordedLookback), today)
		if err != nil {
			return err
		}
		days := []string{}
		for of, buckets := range listened {
			if buckets > 0 {
				days = append(days, of.String())
			}
		}
		slices.Sort(days)
		var first, last any
		if len(days) > 0 {
			first, last = days[0], days[len(days)-1]
		}
		found.Set("saxo_recorder", pyjson.Obj("days_recorded_in_last_30", len(days), "first", first, "last", last))
		if r.Assets == nil {
			return nil
		}
		feed, err := r.Assets.CapitalAssets(ctx)
		if err != nil {
			return err
		}
		lines := []any{}
		for _, row := range feed {
			lines = append(lines, pyjson.Obj("ref", "capital/"+pytext.Str(row.Get("epic")), "indice", row.Get("label"),
				"first", isoMoment(row.Get("first_t")), "last", isoMoment(row.Get("last_t"))))
		}
		found.Set("capital_feed", lines)
		return nil
	}
	if err := recorded(); postgres.Failed(err) {
		found.Set("database", "unavailable")
	} else if err != nil {
		return nil, err
	}
	if r.History != nil {
		days := r.History.Days("us100")
		var first, last any
		if len(days) > 0 {
			first, last = days[0].String(), days[len(days)-1].String()
		}
		found.Set("dukascopy_us100", pyjson.Obj("days", len(days), "first", first, "last", last))
	}
	return found, nil
}

func (r *Research) journalSaid() (*pyjson.Object, error) {
	experiments, err := r.Journal.Experiments()
	if err != nil {
		return nil, err
	}
	families, open, concluded := &pyjson.Object{}, []any{}, 0
	for _, one := range experiments {
		before, _ := families.Get(one.Family).(int64)
		families.Set(one.Family, before+one.Trials)
		if one.Verdict != "" {
			concluded++
			continue
		}
		open = append(open, pyjson.Obj("id", one.ID, "title", one.Title, "family", one.Family, "trials", one.Trials, "runs", len(one.Runs)))
	}
	var lockbox any
	if box := r.Journal.LockBox(); box != nil {
		said := box.Object()
		lockbox = pyjson.Obj("from", said.Get("from"), "to", said.Get("to"))
	}
	return pyjson.Obj("open_experiments", open, "concluded", concluded, "trials_by_family", families, "lockbox", lockbox), nil
}

func (s *Server) statusTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "status", Run: s.research.status},
		// Export-sized: the answer is the tool's own, already held to that tool's size.
		{Name: "job_wait", Export: true, Run: s.jobWait},
	}
}

func (s *Server) jobWait(ctx context.Context, a *pyjson.Object) (any, error) {
	return s.runner.JobWait(ctx, a.Text("job_id"), float64(max(0, min(whole(a, "seconds"), mostWait))))
}

func (r *Research) status(ctx context.Context, _ *pyjson.Object) (any, error) {
	caller, known := endpoint.CallerOf(ctx)
	var export any
	if r.Export != nil {
		if said := r.Export.Status(); said != nil && said.Len() > 0 {
			export = picked(said, []string{"enabled", "state", "days", "last"})
		}
	}
	data, err := r.dataAtHand(ctx)
	if err != nil {
		return nil, err
	}
	var line any = "switched off in the configuration (admin.backtests_enabled)"
	if r.Backtests != nil {
		running, waiting := r.Backtests.Line()
		line = pyjson.Obj("running", compactedList(running), "waiting", len(waiting), "claude_waiting", r.Backtests.WaitingOf(claude),
			"claude_may_wait", r.Limits.WaitingRuns, "code_digest", r.Code)
	}
	journal, err := r.journalSaid()
	if err != nil {
		return nil, err
	}
	var free, token any
	if gigabytes, ok := r.FreeDisk(); ok {
		free = gigabytes
	}
	if known {
		token = pyjson.Obj("name", caller.Name, "expires_at", orNone(caller.EndsAt))
	}
	return compacted(pyjson.Obj(
		"server", pyjson.Obj("version", r.Version, "time", r.Now().UTC().Format(utcSecond), "timezone", r.Zone.String(), "release", r.release()),
		"market", r.market(r.Now()),
		"indices", r.allowedIndices(),
		"data", data,
		"backtests", line,
		"journal", journal,
		"research_export", export,
		"pine_runner", r.PineRunner != nil && r.PineRunner(),
		"free_disk_gb", free,
		"token", token,
		"limits", r.Limits.Object(),
	)), nil
}
