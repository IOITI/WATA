package conversations

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/transcript"
	"github.com/IOITI/wata/internal/admin/agent/uploads"
	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/docs"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The kinds of things a conversation is about.
const (
	kindRun      = "run"
	kindScript   = "script"
	kindPosition = "position"
	kindSignal   = "signal"
	kindDay      = "day"
	kindIncident = "incident"
	kindBriefing = "briefing"
	kindRule     = "rule"
	kindChange   = "change"
	kindDraft    = "draft"
	kindLuxAlgo  = "luxalgo"
	kindCause    = "cause" // of a strategy's sessions: <strategy>/<cause>
	kindSizes    = "sizes" // a run beside itself on other bar sizes, by the id of any of them
	kindTogether = "portfolio"
	kindDoc      = "doc" // a page of WATA's documentation: "trading/exits"
	kindFile     = "file"
)

var (
	subjectKinds = []string{kindRun, kindScript, kindPosition, kindSignal, kindDay, kindIncident, kindBriefing, kindRule,
		kindChange, kindDraft, kindLuxAlgo, kindCause, kindSizes, kindTogether, kindDoc}
	attachable = []string{kindRun, kindScript, kindRule, kindPosition, kindSignal, kindDay, kindIncident, kindLuxAlgo, kindCause, kindSizes, kindTogether,
		kindDoc}
)

// As Python's patterns read them, \d being any digit, but for a last line end, which its $ lets through.
var (
	reviewID = regexp.MustCompile(`^[0-9a-f]{8}$`)
	dayForm  = regexp.MustCompile(`^\p{Nd}{4}-\p{Nd}{2}-\p{Nd}{2}$`)
	moment   = regexp.MustCompile(`^\p{Nd}{4}-\p{Nd}{2}-\p{Nd}{2} \p{Nd}{2}:\p{Nd}{2}$`)
	healthID = regexp.MustCompile(`^[a-z_]{2,32}$`)
	slugForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,120}$`)
	linked   = regexp.MustCompile(`\[([^\[\]\n]{1,200})\]\([^()\s\p{Z}\x0b\x1c-\x1f\x{85}]{1,300}\)`)
)

// Ask is a conversation to begin.
type Ask struct {
	Subject       *pyjson.Object // nil for none
	Prompt, By    string
	Model, Effort string // empty for the last or the settings'
	// Attach is what is attached besides the page's subject; the conversation is about the first.
	Attach []*pyjson.Object
	// Debrief is a daily debrief's day and what its request may cost; Job one the console asks by itself (a briefing, a
	// triage, a dossier): its kind, title, what its first request may cost (max_usd) and its backtests.
	Debrief, Job *pyjson.Object
	// Files are kept with it before its first request starts (the draft a review is about).
	Files []File

	task *pyjson.Object
}

// File is a file of a conversation.
type File struct{ Name, Text string }

func checkedPrompt(prompt string) (string, error) {
	stripped := pytext.Strip(prompt)
	if stripped == "" {
		return "", refuse.Invalidf("Ask the agent something")
	}
	if pytext.Len(prompt) > maxPrompt {
		return "", refuse.Invalidf("A request is 8,000 characters at most")
	}
	return stripped, nil
}

func titleOf(prompt string) string {
	lines := pytext.SplitLines(pytext.Strip(prompt))
	first := ""
	if len(lines) > 0 {
		first = linked.ReplaceAllString(lines[0], "${1}")
	}
	if utf8.RuneCountInString(first) <= maxTitle {
		return first
	}
	return pytext.Head(first, maxTitle-1) + "…"
}

// identity tells two things attached apart: a script's versions, an incident's moments, a run's days each their own.
func identity(entry *pyjson.Object) string {
	var which any
	for _, key := range []string{"version", "at", "day"} {
		if which = entry.Get(key); pyjson.Truthy(which) {
			break
		}
	}
	return pytext.Repr(pytext.Str(entry.Get("kind"))) + pytext.Repr(pytext.Str(entry.Get("id"))) + pytext.ReprOf(which)
}

func labelOf(entry *pyjson.Object) string {
	if label := entry.Get("label"); pyjson.Truthy(label) {
		return pytext.Str(label)
	}
	return pytext.Str(entry.Get("name"))
}

// subject is what a conversation is about, checked and named; nil for none.
func (a *Agent) subject(ctx context.Context, subject *pyjson.Object) (*pyjson.Object, error) {
	if subject.Len() == 0 {
		return nil, nil
	}
	kind, id := subject.Text("kind"), subject.Text("id")
	if !slices.Contains(subjectKinds, kind) || id == "" {
		return nil, refuse.Invalidf("A conversation is about a run, a script, a position, a signal, a day, an incident, " +
			"the day ahead, a signal rule, a change reviewed before it is saved or an indicator of LuxAlgo's Library")
	}
	switch kind {
	case kindLuxAlgo:
		return a.luxalgoSubject(ctx, id)
	case kindCause:
		return a.causeSubject(ctx, id)
	case kindSizes:
		run, err := a.storedSubject(kindRun, id, nil)
		if err != nil {
			return nil, err
		}
		return run.Set("kind", kindSizes).Set("label", "Bar sizes, "+pytext.Str(run.Get("label"))), nil
	case kindTogether:
		if a.PortfolioName == nil {
			return nil, refuse.NotPossiblef("The portfolios cannot be read here")
		}
		name, err := a.PortfolioName(id)
		if err != nil {
			return nil, err
		}
		return pyjson.Obj("kind", kindTogether, "id", id, "label", name), nil
	case kindDoc:
		section, name, _ := strings.Cut(id, "/")
		page, err := docs.Read().Page(section, name)
		if err != nil {
			return nil, err
		}
		return pyjson.Obj("kind", kindDoc, "id", id, "label", page.Title), nil
	case kindRun, kindScript, kindRule:
		stored, err := a.storedSubject(kind, id, subject.Get("version"))
		if err == nil && kind == kindRun && subject.Get("day") != nil {
			return a.runDay(stored, subject.Get("day"))
		}
		return stored, err
	case kindChange, kindDraft:
		return a.reviewed(subject)
	case kindIncident:
		at := subject.Text("at")
		if !healthID.MatchString(id) || !moment.MatchString(at) {
			return nil, refuse.Invalidf("An incident is an entry of the health and a moment: YYYY-MM-DD HH:MM (UTC)")
		}
		return pyjson.Obj("kind", kindIncident, "id", id, "at", at,
			"label", strings.ReplaceAll(id, "_", " ")+" at "+at+" UTC"), nil
	case kindDay, kindBriefing:
		if !dayForm.MatchString(id) {
			return nil, refuse.Invalidf("A day is YYYY-MM-DD")
		}
		label := "the day of " + id
		if kind == kindBriefing {
			label = "the day ahead, " + id
		}
		return pyjson.Obj("kind", kind, "id", id, "label", label), nil
	}
	if a.Position == nil || a.Journal == nil {
		return nil, refuse.NotPossiblef("WATA's positions and signals cannot be read here")
	}
	if kind == kindPosition {
		position, err := a.Position(ctx, id)
		if err != nil {
			return nil, err
		}
		if position == nil {
			return nil, refuse.Invalidf("%s", "WATA has no position "+id)
		}
		var said []string
		for _, key := range []string{"action", "instrument_name"} {
			if part := position.Get(key); pyjson.Truthy(part) {
				said = append(said, pytext.Str(part))
			}
		}
		label := strings.Join(said, " ")
		if label == "" {
			label = "position " + id
		}
		return pyjson.Obj("kind", kindPosition, "id", id, "label", label), nil
	}
	day := subject.Text("day")
	if !dayForm.MatchString(day) {
		return nil, refuse.Invalidf("A signal is named with its day: YYYY-MM-DD")
	}
	date, err := pytime.ParseDate(day)
	if err != nil {
		return nil, err
	}
	rows, err := a.Journal(ctx, date)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Get("signal_uuid") == id {
			action := "the"
			if said := row.Get("action"); pyjson.Truthy(said) {
				action = pytext.Str(said)
			}
			return pyjson.Obj("kind", kindSignal, "id", id, "day", day, "label", action+" signal of "+day), nil
		}
	}
	return nil, refuse.Invalidf("%s", "No signal "+id+" on "+day)
}

func (a *Agent) luxalgoSubject(ctx context.Context, slug string) (*pyjson.Object, error) {
	if a.LuxAlgo == nil {
		return nil, refuse.NotPossiblef("LuxAlgo's tools are switched off (admin.luxalgo_enabled)")
	}
	if !slugForm.MatchString(slug) {
		return nil, refuse.Invalidf("A LuxAlgo indicator is named by its slug: lowercase letters, digits and dashes")
	}
	indicator, err := a.LuxAlgo(ctx, slug)
	if err != nil {
		return nil, refuse.NotPossiblef("%s",
			pytext.Head("LuxAlgo could not be asked for "+slug+": "+err.Error(), 300))
	}
	if indicator == nil {
		return nil, refuse.Invalidf("%s", "LuxAlgo's Library has no indicator "+slug)
	}
	name := slug
	if said := indicator.Get("name"); pyjson.Truthy(said) {
		name = pytext.Str(said)
	}
	return pyjson.Obj("kind", kindLuxAlgo, "id", slug, "label", "LuxAlgo's "+name), nil
}

// causeSubject is a cause that the days of a strategy are noted for.
func (a *Agent) causeSubject(ctx context.Context, id string) (*pyjson.Object, error) {
	strategy, cause, _ := strings.Cut(id, "/")
	if !daynotes.IsAbout(strategy) || !slices.Contains(daynotes.Causes, cause) {
		return nil, refuse.Invalidf("A cause is named with its strategy: rule:<id>/<cause>, configuration:<id>/<cause> or script:<id>/<cause>")
	}
	if a.StrategyName == nil {
		return nil, refuse.NotPossiblef("The market days are not available on this admin")
	}
	name, err := a.StrategyName(ctx, strategy)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("kind", kindCause, "id", id, "label", strings.ReplaceAll(cause, "_", " ")+", "+name), nil
}

func (a *Agent) storedSubject(kind, id string, version any) (*pyjson.Object, error) {
	switch kind {
	case kindRule:
		rule, err := a.Rule(id)
		if errors.Is(err, pine.ErrNotFound) {
			return nil, refuse.Invalidf("%s", "WATA has no signal rule "+id)
		}
		if err != nil {
			return nil, err
		}
		return pyjson.Obj("kind", kindRule, "id", id, "label", rule.Name), nil
	case kindRun:
		if a.Backtests == nil {
			return nil, refuse.NotPossiblef("Backtests are switched off in the configuration (admin.backtests_enabled)")
		}
		run, err := a.Backtests.Get(id)
		if err != nil {
			return nil, err
		}
		label := any(id)
		if name := run.Get("name"); pyjson.Truthy(name) {
			label = name
		}
		return pyjson.Obj("kind", kindRun, "id", id, "label", label), nil
	}
	script, err := a.Scripts.Script(id)
	if err != nil {
		return nil, err
	}
	number := int64(script.Version)
	if version != nil {
		asked, is := pyjson.Whole(version)
		if !is || !pyjson.IsInt(version) || !(1 <= asked && asked <= number) {
			return nil, refuse.Invalidf("%s", pytext.Repr(script.Name)+" has no version "+pytext.Str(version))
		}
		number = asked
	}
	return pyjson.Obj("kind", kindScript, "id", id, "label", script.Name, "version", number), nil
}

// runDay is a day of a finished run, one of its own: asked from the run's day page.
func (a *Agent) runDay(run *pyjson.Object, given any) (*pyjson.Object, error) {
	day, is := given.(string)
	if !is || !dayForm.MatchString(day) {
		return nil, refuse.Invalidf("A run's day is YYYY-MM-DD")
	}
	days, err := a.Backtests.Days(run.Text("id"))
	if refuse.Is(err, refuse.NotPossible) {
		return nil, refuse.Invalidf("This backtest has no results yet: its days can be asked about once it is done")
	}
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(days, func(entry *pyjson.Object) bool { return entry.Get("day") == day }) {
		return nil, refuse.Invalidf("%s", day+" is not one of the run's days")
	}
	date, err := pytime.ParseDate(day)
	if err != nil {
		return nil, err
	}
	run.Set("day", day).Set("label", pytext.Str(run.Get("label"))+", "+date.Format("Mon 02 Jan 2006"))
	return run, nil
}

// reviewed is a change reviewed before it is saved, as the review's route made it.
func (a *Agent) reviewed(subject *pyjson.Object) (*pyjson.Object, error) {
	id := subject.Text("id")
	if !reviewID.MatchString(id) {
		return nil, refuse.Invalidf("A review is asked from the page that edits what it reviews")
	}
	label := ""
	if said := subject.Get("label"); pyjson.Truthy(said) {
		label = pytext.Head(pytext.Str(said), maxTitle)
	}
	if subject.Text("kind") == kindChange {
		change, _ := subject.Get("change").(*pyjson.Object)
		if change == nil || (change.Get("of") != "config" && change.Get("of") != "rule") {
			return nil, refuse.Invalidf("A review is asked from the page that edits what it reviews")
		}
		written, err := pyjson.Marshal(change, pyjson.Style{})
		if err != nil {
			return nil, err
		}
		if utf8.RuneCount(written) > maxChangeChars {
			return nil, refuse.Invalidf("This change is too large to review at once: review it in parts")
		}
		return pyjson.Obj("kind", kindChange, "id", id, "label", label, "change", change), nil
	}
	script, err := a.Scripts.Script(subject.Text("script_id"))
	if err != nil {
		return nil, err
	}
	given := subject.Get("base_version")
	base, is := pyjson.Whole(given)
	if !is || !pyjson.IsInt(given) || !(1 <= base && base <= int64(script.Version)) {
		return nil, refuse.Invalidf("%s", pytext.Repr(script.Name)+" has no version "+pytext.Str(given))
	}
	if label == "" {
		label = "a draft of " + script.Name
	}
	return pyjson.Obj("kind", kindDraft, "id", id, "label", label, "script_id", script.ID, "base_version", base), nil
}

// attached is what a request attaches, checked before anything is kept: five at most in a conversation with what it
// holds, none twice.
func (a *Agent) attached(ctx context.Context, attach, held []*pyjson.Object) ([]*pyjson.Object, error) {
	if len(attach) == 0 {
		return nil, nil
	}
	if len(held)+len(attach) > MaxAttached {
		return nil, refuse.Invalidf("A conversation has %d things attached at most", MaxAttached)
	}
	seen := map[string]bool{}
	for _, entry := range held {
		seen[identity(entry)] = true
	}
	var checked []*pyjson.Object
	for _, entry := range attach {
		kind := entry.Text("kind")
		var found *pyjson.Object
		switch {
		case kind == kindFile:
			described, err := a.Uploads.Describe(entry.Text("id"))
			if errors.Is(err, uploads.ErrUnknown) {
				return nil, refuse.Invalidf("A file attached is no longer waiting to be sent: attach it again")
			}
			if err != nil {
				return nil, err
			}
			found = pyjson.Obj("kind", kindFile)
			for key, value := range described.All() {
				found.Set(key, value)
			}
		case slices.Contains(attachable, kind):
			var err error
			if found, err = a.subject(ctx, entry); err != nil {
				return nil, err
			}
		default:
			return nil, refuse.Invalidf("Attach a run, a script, a signal rule, a position, a signal, a day, an incident " +
				"or a file")
		}
		if seen[identity(found)] {
			return nil, refuse.Invalidf("%s", labelOf(found)+" is attached already")
		}
		seen[identity(found)] = true
		checked = append(checked, found)
	}
	return checked, nil
}

type taken struct {
	id   string
	data []byte
}

// take takes the files attached out of those staged: kept with the conversation they are sent in.
func (a *Agent) take(attached []*pyjson.Object) ([]taken, error) {
	var out []taken
	for _, entry := range attached {
		if entry.Get("kind") != kindFile {
			continue
		}
		_, data, err := a.Uploads.Take(entry.Text("id"))
		if errors.Is(err, uploads.ErrUnknown) {
			return nil, refuse.Invalidf("%s", pytext.Str(entry.Get("name"))+" is no longer waiting to be sent: attach it again")
		}
		if err != nil {
			return nil, err
		}
		out = append(out, taken{entry.Text("id"), data})
	}
	return out, nil
}

func (a *Agent) writeTaken(id string, files []taken) error {
	for _, file := range files {
		if err := a.Store.WriteAttachment(id, file.id, file.data); err != nil {
			return err
		}
	}
	return nil
}

// checkReadable sends no image to a model the Models API says reads none, nor a PDF to one that reads no PDF.
func (a *Agent) checkReadable(model string, attached []*pyjson.Object) error {
	entry := a.modelEntry(model)
	for _, one := range []struct{ kind, key, said string }{
		{uploads.Image, "images", "images"}, {uploads.PDF, "pdfs", "PDFs"},
	} {
		if entry.Get(one.key) == false && slices.ContainsFunc(attached, func(found *pyjson.Object) bool {
			return found.Get("kind") == kindFile && found.Get("type") == one.kind
		}) {
			return refuse.Invalidf("%s", entry.Text("label")+" does not read "+one.said+": choose another model")
		}
	}
	return nil
}

func withRequest(entry *pyjson.Object, request int) *pyjson.Object {
	return entry.Clone().Set("request", request)
}

func anys(objects []*pyjson.Object) []any {
	out := make([]any, len(objects))
	for i, object := range objects {
		out[i] = object
	}
	return out
}

// Create makes a conversation, its first request queued.
func (a *Agent) Create(ctx context.Context, ask Ask) (*pyjson.Object, error) {
	if err := a.checkRoom(); err != nil {
		return nil, err
	}
	if err := a.checkKey(ctx); err != nil {
		return nil, err
	}
	prompt, err := checkedPrompt(ask.Prompt)
	if err != nil {
		return nil, err
	}
	a.refreshSoon(ctx)
	model, effort, err := a.choice(ask.Model, ask.Effort, nil)
	if err != nil {
		return nil, err
	}
	subject, err := a.subject(ctx, ask.Subject)
	if err != nil {
		return nil, err
	}
	var given []*pyjson.Object
	if subject != nil {
		given = []*pyjson.Object{subject}
	}
	attached, err := a.attached(ctx, ask.Attach, given)
	if err != nil {
		return nil, err
	}
	everything := append(slices.Clone(given), attached...)
	if err := a.checkReadable(model, everything); err != nil {
		return nil, err
	}
	if subject == nil {
		for _, entry := range attached {
			if entry.Get("kind") != kindFile {
				subject = entry
				break
			}
		}
	}
	files, err := a.take(attached)
	if err != nil {
		return nil, err
	}
	now := a.clock()
	id := store.NewID(now)
	var title string
	switch {
	case ask.Debrief != nil:
		date, err := pytime.ParseDate(ask.Debrief.Text("day"))
		if err != nil {
			return nil, err
		}
		title = "Debrief of " + date.Format("Mon 02 Jan 2006")
	case pyjson.Truthy(ask.Job.Get("title")):
		title = pytext.Head(ask.Job.Text("title"), maxTitle)
	case ask.task.Len() > 0:
		title = titleOf(ask.task.Text("goal"))
	default:
		title = titleOf(prompt)
	}
	var about any
	if subject != nil {
		about = subject
	}
	stamped := store.Stamp(now)
	meta := pyjson.Obj(
		"id", id, "title", title, "subject", about, "status", "queued", "model", model, "effort", effort,
		"created_at", stamped, "updated_at", stamped, "by", pyjson.TextOrNull(ask.By), "request", 0, "requests", 1,
		"cost_usd", 0.0, "usage", pyjson.Obj(), "digest", loop.DigestOf(a.Tools.Definitions()), "outcome", nil, "error", nil,
		"retry", false,
	)
	if ask.task != nil {
		meta.Set("task", ask.task)
	}
	if ask.Debrief != nil {
		meta.Set("debrief", ask.Debrief)
	}
	if ask.Job != nil {
		meta.Set("job", ask.Job)
	}
	var shared []*pyjson.Object
	if len(attached) > 0 {
		// What it holds, each with the request it came with: it is listed beside each.
		held := make([]*pyjson.Object, len(everything))
		for i, entry := range everything {
			held[i] = withRequest(entry, 0)
		}
		meta.Set("attached", anys(held))
		shared = everything
	}
	err = a.queuing(id, func() error {
		if err := a.Store.Create(meta); err != nil {
			return err
		}
		for _, file := range ask.Files {
			if err := a.Store.WriteFile(id, file.Name, file.Text); err != nil {
				return err
			}
		}
		return a.writeTaken(id, files)
	})
	if err != nil {
		return nil, err
	}
	err = a.askedNow(id, asking{prompt: prompt, subject: subject, by: ask.By, model: model, effort: effort, attached: shared})
	return meta, err
}

// Again is one more request of a conversation.
type Again struct {
	Prompt, By    string
	Model, Effort string // empty for the conversation's last
	Attach        []*pyjson.Object
}

// Ask asks a conversation again.
func (a *Agent) Ask(ctx context.Context, id string, again Again) (*pyjson.Object, error) {
	if err := a.checkRoom(); err != nil {
		return nil, err
	}
	if err := a.checkKey(ctx); err != nil {
		return nil, err
	}
	prompt, err := checkedPrompt(again.Prompt)
	if err != nil {
		return nil, err
	}
	// With nothing attached, the checks and the writing are one step, as Python's event loop makes them; the checks of
	// what is attached read elsewhere meanwhile.
	a.state.Lock()
	locked := true
	unlock := func() {
		if locked {
			locked = false
			a.state.Unlock()
		}
	}
	defer unlock()
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, err
	}
	if isUnderWay(meta.Get("status")) {
		return nil, refuse.NotPossiblef("The agent is still working on this conversation: wait for its answer, or stop it")
	}
	if err := claudeHolds(meta); err != nil {
		return nil, err
	}
	model, effort, err := a.choice(again.Model, again.Effort, meta)
	if err != nil {
		return nil, err
	}
	// What it holds already: a conversation begun before things could be attached holds its subject alone.
	held := meta.Objects("attached")
	if len(held) == 0 && meta.In("subject").Len() > 0 {
		held = []*pyjson.Object{withRequest(meta.In("subject"), 0)}
	}
	if len(again.Attach) > 0 {
		unlock()
	}
	attached, err := a.attached(ctx, again.Attach, held)
	if err != nil {
		return nil, err
	}
	if err := a.checkReadable(model, append(slices.Clone(held), attached...)); err != nil {
		return nil, err
	}
	files, err := a.take(attached)
	if err != nil {
		return nil, err
	}
	previous, _ := pyjson.Whole(meta.Get("request"))
	request := int(previous) + 1
	more := &pyjson.Object{}
	if len(attached) > 0 {
		all := slices.Clone(held)
		for _, entry := range attached {
			all = append(all, withRequest(entry, request))
		}
		more.Set("attached", anys(all))
	}
	// What Claude did on a research task that is over, which the agent was not told.
	told, kept, err := a.claudeSaid(meta)
	if err != nil {
		return nil, err
	}
	for key, value := range kept.All() {
		more.Set(key, value)
	}
	if request == 0 {
		// A task Claude alone worked on: the prompt and the tools its first request is sent under.
		more.Set("digest", loop.DigestOf(a.Tools.Definitions()))
	}
	var updated *pyjson.Object
	err = a.queuing(id, func() error {
		if !locked {
			a.state.Lock()
			locked = true
		}
		// Another request may have been asked, or Claude have taken it, since it was read above. Python took both requests.
		current, err := a.Store.Meta(id)
		if err != nil {
			return err
		}
		if isUnderWay(current.Get("status")) || !pyjson.Equal(current.Get("request"), meta.Get("request")) {
			return refuse.NotPossiblef("The agent is still working on this conversation: wait for its answer, or stop it")
		}
		if err := claudeHolds(current); err != nil {
			return err
		}
		if err := a.writeTaken(id, files); err != nil {
			return err
		}
		count, _ := pyjson.Whole(meta.Get("requests"))
		if count == 0 {
			count = int64(request)
		}
		changes := pyjson.Obj("status", "queued", "request", request, "requests", count+1, "updated_at", a.stamp(),
			"outcome", nil, "error", nil, "retry", false, "model", model, "effort", effort)
		for key, value := range more.All() {
			changes.Set(key, value)
		}
		updated, err = a.Store.UpdateMeta(id, changes)
		return err
	})
	if err != nil {
		return nil, err
	}
	err = a.askedNow(id, asking{request: request, prompt: prompt, by: again.By, model: model, effort: effort,
		attached: attached, told: told})
	return updated, err
}

// asking is a request as it is asked.
type asking struct {
	request                         int
	prompt, by, model, effort, told string
	subject                         *pyjson.Object
	attached                        []*pyjson.Object
}

func (a *Agent) askedNow(id string, ask asking) error {
	// shared: the conversation's subject, as the pages of before read it; attached: all the request shares; told: what
	// the console tells the agent beside it (Claude's work on the task).
	var shared any
	if ask.subject != nil {
		shared = ask.subject
	}
	event := pyjson.Obj("at", a.stamp(), "event", "request", "request", ask.request, "prompt", ask.prompt, "shared", shared,
		"attached", anys(ask.attached), "by", pyjson.TextOrNull(ask.by), "model", ask.model, "effort", ask.effort)
	if ask.told != "" {
		event.Set("told", ask.told)
	}
	if err := a.Store.Append(id, store.Activity, event); err != nil {
		return err
	}
	a.enqueue(id, false)
	a.changed(id)
	return nil
}

// Retry takes a request that failed (the API out of reach, no key then) up again from where it stopped.
func (a *Agent) Retry(id string) (*pyjson.Object, error) {
	if err := a.checkRoom(); err != nil {
		return nil, err
	}
	meta, err := a.retrying(id)
	if err != nil {
		return nil, err
	}
	a.enqueue(id, true)
	a.changed(id)
	return meta, nil
}

func (a *Agent) retrying(id string) (*pyjson.Object, error) {
	a.state.Lock()
	defer a.state.Unlock()
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, err
	}
	if meta.Get("status") != loop.Failed {
		return nil, refuse.NotPossiblef("Only a request that failed is taken up again: ask again instead")
	}
	if err := claudeHolds(meta); err != nil {
		return nil, err
	}
	// What it has cost was added when it failed, and is counted whole at its end: Python added it twice.
	spent, err := a.costOf(id, meta.Get("request"))
	if err != nil {
		return nil, err
	}
	cost := pynum.Round(max(0, orZero(meta.Get("cost_usd"))-spent), 6)
	err = a.queuing(id, func() error {
		meta, err = a.Store.UpdateMeta(id, pyjson.Obj("status", "queued", "error", nil, "cost_usd", cost, "updated_at", a.stamp()))
		return err
	})
	return meta, err
}

// costOf is what the answers kept of a request have cost.
func (a *Agent) costOf(id string, request any) (usd float64, err error) {
	lines, err := a.Store.Read(id, store.Messages)
	for _, line := range lines {
		if pyjson.Equal(line.Get("request"), request) && line.Get("role") == "assistant" {
			usd += orZero(line.Get("usd"))
		}
	}
	return usd, err
}

// Stop has the request under way end between two tool calls.
func (a *Agent) Stop(id string) (*pyjson.Object, error) {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, err
	}
	if !isUnderWay(meta.Get("status")) {
		return nil, refuse.NotPossiblef("Nothing is under way in this conversation")
	}
	a.lock.Lock()
	a.stopping[id] = true
	waiting := !a.working[id]
	a.wake() // held by the pause, it would wait for the resume
	a.lock.Unlock()
	if waiting {
		// Still waiting its turn: the worker that takes it up ends it at once.
		a.changed(id)
	}
	return meta, nil
}

// Conversation is a conversation as its page draws it.
func (a *Agent) Conversation(_ context.Context, id string) (*pyjson.Object, error) {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, err
	}
	a.lock.Lock()
	pending := a.pending[id]
	a.lock.Unlock()
	var snapshot *pyjson.Object
	if pending != nil {
		snapshot = pending.Snapshot()
	}
	activity, err := a.Store.Read(id, store.Activity)
	if err != nil {
		return nil, err
	}
	proposals, err := a.Store.Proposals(id)
	if err != nil {
		return nil, err
	}
	var written any // a nil object would not be a nil "pending"
	if snapshot != nil {
		written = snapshot
	}
	projected := transcript.Project(meta, activity, proposals, written)
	// What Claude did on a research task from outside WATA: its notes, runs, when it took and handed it.
	work, err := a.Store.Read(id, store.Claude)
	if err != nil {
		return nil, err
	}
	return projected.Set("claude_work", anys(work)), nil
}

// List are the conversations, the last changed first; those about a subject ("run:<id>") when one is given.
func (a *Agent) List(subject string) ([]*pyjson.Object, error) {
	metas, err := a.Store.Metas()
	if err != nil {
		return nil, err
	}
	kind, id, _ := strings.Cut(subject, ":")
	listed := []*pyjson.Object{}
	for _, meta := range metas {
		held := meta.Objects("attached")
		if subject != "" && !slices.ContainsFunc(append([]*pyjson.Object{meta.In("subject")}, held...),
			func(one *pyjson.Object) bool { return one.Get("kind") == kind && one.Get("id") == id }) {
			continue
		}
		line := picked(meta, "id", "title", "subject", "status", "model", "created_at", "updated_at", "requests", "cost_usd",
			"outcome", "error", "by")
		var task any
		if said := taskLine(meta.In("task")); said != nil {
			task = said
		}
		listed = append(listed, line.Set("attached", len(meta.List("attached"))).Set("task", task))
	}
	return listed, nil
}

// taskLine is what a list of conversations says of a task: its state and budget, not its conclusion.
func taskLine(task *pyjson.Object) *pyjson.Object {
	if task.Len() == 0 {
		return nil
	}
	return picked(task, "state", "budget", "spent_usd", "backtests", "deadline", "ended_because", "question", "handover",
		"follows", "followed_by").Set("worker", workerOf(task))
}

// Attachment is a file of a conversation and what is said of it: one the operator attached, as given (a text cleaned),
// or a picture one of its tools gave.
func (a *Agent) Attachment(id, file string) (*pyjson.Object, []byte, error) {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, nil, err
	}
	unknown := &refuse.Error{Kind: refuse.NotFound, Said: "No file " + pytext.Repr(file) + " in " + id,
		Cause: uploads.ErrUnknown}
	for _, entry := range append(meta.Objects("attached"), meta.Objects("pictures")...) {
		kind := entry.Get("kind")
		if (kind != kindFile && entry.Has("kind")) || entry.Get("id") != file {
			continue
		}
		data, there, err := a.Store.ReadAttachment(id, file)
		if err != nil {
			return nil, nil, err
		}
		if !there {
			return nil, nil, unknown
		}
		return entry, data, nil
	}
	return nil, nil, unknown
}

// Rename gives a conversation another title.
func (a *Agent) Rename(id, title string) (*pyjson.Object, error) {
	stripped := pytext.Strip(title)
	if stripped == "" {
		return nil, refuse.Invalidf("A conversation's title is a few words")
	}
	return a.Store.UpdateMeta(id, pyjson.Obj("title", pytext.Head(stripped, maxTitle)))
}

// Remove removes a conversation that is not under way, and its verdicts.
func (a *Agent) Remove(id string) error {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return err
	}
	if isUnderWay(meta.Get("status")) {
		return refuse.NotPossiblef("The agent is working on this conversation: stop it first")
	}
	if err := a.Store.Remove(id); err != nil {
		return err
	}
	if a.Verdicts != nil {
		_, err = a.Verdicts.Forget([]string{id})
	}
	return err
}

// Feedback keeps what the operator thought of one of the answers: "like", "dislike", or nil.
func (a *Agent) Feedback(id string, request int, value any) error {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return err
	}
	last, _ := pyjson.Whole(meta.Get("request"))
	if (value != nil && value != "like" && value != "dislike") || !(0 <= request && int64(request) <= last) {
		return refuse.Invalidf("Feedback is like, dislike or none, on one of the conversation's requests")
	}
	if err := a.Store.Append(id, store.Activity,
		pyjson.Obj("at", a.stamp(), "event", "feedback", "request", request, "value", value)); err != nil {
		return err
	}
	a.changed(id)
	return nil
}

// Settle applies a proposal, or puts it aside.
func (a *Agent) Settle(ctx context.Context, id, proposal string, apply bool, by string) (settled *pyjson.Object, err error) {
	if apply {
		settled, err = a.Proposals.Apply(ctx, id, proposal, by)
	} else {
		settled, err = a.Proposals.Dismiss(id, proposal, by)
	}
	if err != nil {
		return nil, err
	}
	a.changed(id)
	return settled, nil
}

// IntoEditor puts a script's change, proposed on a draft reviewed, in the operator's editor: applied, nothing saved.
func (a *Agent) IntoEditor(id, proposal, by string) (*pyjson.Object, error) {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return nil, err
	}
	if meta.In("subject").Get("kind") != kindDraft {
		return nil, refuse.Invalidf("Only a change proposed on a draft reviewed is put in the editor")
	}
	settled, err := a.Proposals.IntoEditor(id, proposal, by)
	if err != nil {
		return nil, err
	}
	a.changed(id)
	return settled, nil
}

// PendingSettings is a change of settings not applied yet: the page previews and saves it with the editor.
func (a *Agent) PendingSettings(id, proposal string) (*pyjson.Object, error) {
	if _, err := a.Store.Meta(id); err != nil {
		return nil, err
	}
	return a.Proposals.PendingSettings(id, proposal)
}

// SettingsSaved marks a change of settings applied, once saved.
func (a *Agent) SettingsSaved(id, proposal, by string, saved *pyjson.Object) (*pyjson.Object, error) {
	settled, err := a.Proposals.SettingsSaved(id, proposal, by, saved)
	if err != nil {
		return nil, err
	}
	a.changed(id)
	return settled, nil
}

// SetPause pauses the agent, or resumes it. Nothing new is asked while it is paused, and nothing starts: a request under way
// goes on to its end, one that waits its turn, a research task's next one included, waits for the resume.
func (a *Agent) SetPause(paused bool, by string) (*pyjson.Object, error) {
	if !paused {
		a.giveBack()
	}
	pause, err := a.Store.SetPause(paused, pyjson.TextOrNull(by), a.clock())
	if err != nil {
		return nil, err
	}
	a.lock.Lock()
	a.wake()
	a.lock.Unlock()
	return pause, nil
}

// giveBack moves the deadline of each research task that the pause holds by the time that it held it, as an answer does by the
// time that its question waited: a task's hours are those that it may work.
func (a *Agent) giveBack() {
	pause, err := a.Store.Pause()
	if err != nil || pause.Len() == 0 {
		return // SetPause says what it cannot do
	}
	a.lock.Lock()
	held := slices.Clone(a.queue)
	a.lock.Unlock()
	for _, one := range held {
		if err := a.gaveBack(one.id, pause.Text("since")); err != nil && !errors.Is(err, store.ErrUnknown) {
			a.Log.Warn("The research task "+one.id+" does not get back the time that the pause held it", "error", err)
		}
	}
}

func (a *Agent) gaveBack(id, since string) error {
	a.state.Lock()
	defer a.state.Unlock()
	meta, err := a.Store.Meta(id)
	if err != nil {
		return err
	}
	task := meta.In("task").Clone()
	if task.Get("state") != taskWorking {
		return nil
	}
	activity, err := a.Store.Read(id, store.Activity)
	if err != nil {
		return err
	}
	// Held since the pause, or since it was asked when the task asked it during the pause.
	request, _ := pyjson.Whole(meta.Get("request"))
	from, err := seconds(max(since, newest(activity, "request", int(request)).Text("at")))
	if err != nil {
		return err
	}
	deadline, err := seconds(task.Text("deadline"))
	if err != nil {
		return err
	}
	task.Set("deadline", store.Stamp(deadline+max(0, a.clock()-from)))
	if _, err = a.Store.UpdateMeta(id, pyjson.Obj("task", task)); err != nil {
		return err
	}
	a.changed(id)
	return nil
}

// Artefacts is what conversations made, newest first, with the title of the conversation each comes from.
func (a *Agent) Artefacts() ([]*pyjson.Object, error) {
	titles, err := a.Titles()
	if err != nil {
		return nil, err
	}
	lines, err := a.Store.Artefacts()
	if err != nil {
		return nil, err
	}
	listed := []*pyjson.Object{}
	for _, line := range slices.Backward(lines) {
		if title, is := titles[line.Text("conversation")]; is {
			listed = append(listed, line.Clone().Set("title_of", title))
		}
	}
	return listed, nil
}

// Titles are the conversations' titles, by their ids.
func (a *Agent) Titles() (map[string]any, error) {
	metas, err := a.Store.Metas()
	if err != nil {
		return nil, err
	}
	titles := map[string]any{}
	for _, meta := range metas {
		titles[meta.Text("id")] = meta.Get("title")
	}
	return titles, nil
}
