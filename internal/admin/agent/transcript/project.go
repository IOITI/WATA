package transcript

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// request is one request of a conversation as it is being projected.
type request struct {
	index any
	said  *pyjson.Object
	steps []*pyjson.Object
}

func newRequest(index any) *request {
	return &request{index: index, said: pyjson.Obj(
		"index", index, "prompt", "", "shared", nil, "asked_at", nil, "started_at", nil, "ended_at", nil,
		"status", "queued", "detail", nil, "steps", []any{}, "answer", nil, "proposals", []any{}, "runs", []any{},
		"cost_usd", 0.0, "feedback", nil, "model", nil, "effort", nil, "by", nil, "memory", []any{},
		"charts", []any{}, "verdicts", []any{}, "attached", []any{}, "pictures", []any{})}
}

func (r *request) add(name string, value any) {
	held, _ := r.said.Get(name).([]any)
	r.said.Set(name, append(held, value))
}

func (r *request) step(step *pyjson.Object) {
	r.steps = append(r.steps, step)
	r.add("steps", step)
}

// orNil is value or nil, as Python's "a or b" keeps a truthy a.
func or(value, otherwise any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return otherwise
}

func subset(from *pyjson.Object, names ...string) *pyjson.Object {
	kept := &pyjson.Object{}
	for _, name := range names {
		kept.Set(name, from.Get(name))
	}
	return kept
}

func at(event *pyjson.Object, name string, otherwise any) any {
	if event.Has(name) {
		return event.Get(name)
	}
	return otherwise
}

// Project is a conversation for the pages: its requests in order, each step of each, and what it proposed. meta and
// proposals are the store's, activity its lines; pending is what the answer under way has written so far, or nil.
func Project(meta *pyjson.Object, activity []*pyjson.Object, proposals *pyjson.Object, pending any) *pyjson.Object {
	requests := map[string]*request{}
	steps := map[string]*pyjson.Object{}
	var order []*request
	for _, event := range activity {
		kind, index := event.Get("event"), event.Get("request")
		if kind == "applied" || kind == "dismissed" {
			continue
		}
		name := pytext.ReprOf(index)
		r := requests[name]
		if r == nil {
			r = newRequest(index)
			requests[name] = r
			order = append(order, r)
		}
		moment := event.Get("at")
		var step *pyjson.Object
		if id := event.Get("id"); id != nil {
			step = steps[pytext.ReprOf(id)]
		}
		note := func(prefix string, text any) {
			r.step(pyjson.Obj("kind", "note", "id", prefix+strconv.Itoa(len(r.steps)), "at", moment, "text", text))
		}
		switch {
		case kind == "request":
			// by: the operator's address, or "task" for a research task's next request. attached: what was shared with
			// it, a request of before having its subject alone (shared).
			shared := event.Get("shared")
			attached := []any{}
			if pyjson.Truthy(shared) {
				attached = []any{shared}
			}
			r.said.Set("prompt", at(event, "prompt", ""))
			r.said.Set("shared", shared)
			r.said.Set("asked_at", moment)
			r.said.Set("attached", or(event.Get("attached"), attached))
			r.said.Set("model", event.Get("model"))
			r.said.Set("effort", event.Get("effort"))
			r.said.Set("by", event.Get("by"))
		case kind == "started":
			r.said.Set("status", "running")
			r.said.Set("started_at", or(r.said.Get("started_at"), moment))
			// A request asked before it could choose: the model it ran on, the effort the settings gave.
			r.said.Set("model", or(r.said.Get("model"), event.Get("model")))
			r.said.Set("effort", or(r.said.Get("effort"), event.Get("effort")))
		case kind == "resumed":
			note("resumed-", or(event.Get("text"), "The admin started again: going on."))
			r.said.Set("status", "running")
		case kind == "note":
			note("note-", at(event, "text", ""))
		case kind == "tool":
			made := pyjson.Obj("kind", "tool", "id", event.Get("id"), "tool", event.Get("tool"),
				"input", event.Get("input"), "started_at", moment, "ended_at", nil, "state", "running",
				"output", nil, "progress", nil)
			steps[pytext.ReprOf(event.Get("id"))] = made
			r.step(made)
		case kind == "waiting" && step != nil:
			step.Set("progress", event.Get("detail"))
			r.said.Set("status", "waiting")
		case kind == "tool_done" && step != nil:
			state := "done"
			if pyjson.Truthy(event.Get("is_error")) {
				state = "error"
			}
			step.Set("state", state)
			step.Set("ended_at", moment)
			step.Set("output", event.Get("output"))
			if r.said.Get("status") == "waiting" {
				r.said.Set("status", "running")
			}
		case kind == "run":
			r.add("runs", event.Get("id"))
		case kind == "proposal":
			r.add("proposals", event.Get("id"))
		case kind == "memory":
			r.add("memory", subset(event, "name", "action"))
		case kind == "chart":
			// Drawn under the answer, in the order asked (show_chart).
			chart, _ := event.Get("chart").(*pyjson.Object)
			drawn := chart.Clone()
			drawn.Set("id", event.Get("id"))
			r.add("charts", drawn)
		case kind == "picture":
			// A picture a tool gave, with the step it came with (none: shared at the start).
			picture := subset(event, "file", "title", "size", "tool")
			picture.Set("step", event.Get("id"))
			r.add("pictures", picture)
		case kind == "verdict":
			r.add("verdicts", subset(event, "about", "tone", "line"))
		case kind == "answer":
			r.said.Set("answer", pyjson.Obj("text", at(event, "text", ""), "model", event.Get("model"),
				"stop_reason", event.Get("stop_reason")))
		case kind == "ended":
			r.said.Set("status", at(event, "status", "done"))
			r.said.Set("detail", event.Get("detail"))
			r.said.Set("ended_at", moment)
			r.said.Set("cost_usd", or(event.Get("cost_usd"), 0.0))
			// A tool call cut short by a stop or a restart: said so, never left running.
			for _, one := range r.steps {
				if one.Get("kind") == "tool" && one.Get("state") == "running" {
					one.Set("state", "cancelled")
				}
			}
		case kind == "feedback":
			r.said.Set("feedback", event.Get("value"))
		}
	}
	slices.SortStableFunc(order, func(a, b *request) int {
		x, hasX := pyjson.Number(a.index)
		y, hasY := pyjson.Number(b.index)
		if hasX != hasY {
			if hasX {
				return -1
			}
			return 1
		}
		return cmp.Compare(x, y)
	})
	ordered := []any{}
	for _, r := range order {
		ordered = append(ordered, r.said)
	}
	status, _ := meta.Get("status").(string)
	if len(order) > 0 && slices.Contains(UnderWay, status) {
		last := order[len(order)-1].said
		if said, _ := last.Get("status").(string); slices.Contains(UnderWay, said) {
			last.Set("status", status)
		}
	}
	view := subset(meta, "id", "title", "subject", "status", "model", "effort", "created_at", "updated_at", "usage",
		"cost_usd", "error", "context", "task")
	var proposed []*pyjson.Object
	for _, value := range proposals.All() {
		if proposal, is := value.(*pyjson.Object); is {
			proposed = append(proposed, proposal)
		}
	}
	slices.SortStableFunc(proposed, func(a, b *pyjson.Object) int { return cmp.Compare(a.Text("created_at"), b.Text("created_at")) })
	view.Set("requests", ordered)
	view.Set("proposals", list(proposed))
	view.Set("pending", pending)
	return view
}
