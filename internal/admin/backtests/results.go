package backtests

import (
	"cmp"
	"context"
	"os"
	"slices"

	"github.com/IOITI/wata/internal/admin/autopsy"
	"github.com/IOITI/wata/internal/admin/propfirm"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/backtest/reconciliation"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// ErrNoResults refuses what is read of a run that has found nothing yet.
var ErrNoResults = refuse.NotPossiblef("This backtest has no results yet")

// list are the objects of a file that holds a list.
func (f folder) list(name string) []*pyjson.Object {
	return pyjson.Obj("rows", read(f.file(name))).Objects("rows")
}

// rows are those of a file of results, never nil.
func (r *Runs) rows(id, name string) ([]*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	content := read(run.file(name))
	if content == nil {
		return nil, ErrNoResults
	}
	if rows := pyjson.Obj("rows", content).Objects("rows"); rows != nil {
		return rows, nil
	}
	return []*pyjson.Object{}, nil // there are none, which is not the same as none known
}

// Days are the days of a run, as it left them.
func (r *Runs) Days(id string) ([]*pyjson.Object, error) { return r.rows(id, daysFile) }

// Trades are those of a run.
func (r *Runs) Trades(id string) ([]*pyjson.Object, error) { return r.rows(id, tradesFile) }

// Signals are those of a run, with what became of each.
func (r *Runs) Signals(id string) ([]*pyjson.Object, error) { return r.rows(id, signalsFile) }

// rowsWith keeps the rows that hold a text under a key, all of them for "".
func rowsWith(rows []*pyjson.Object, key, text string) []*pyjson.Object {
	kept := []*pyjson.Object{}
	for _, row := range rows {
		if text == "" || row.Get(key) == text {
			kept = append(kept, row)
		}
	}
	return kept
}

// ofDay is a day as the rows of a run name it, "" for any.
func ofDay(day *pytime.Date) string {
	if day == nil {
		return ""
	}
	return day.String()
}

// Sweep is what a sweep found, combination by combination.
func (r *Runs) Sweep(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	if found := run.object(sweepFile); found != nil {
		return found, nil
	}
	return nil, ErrNoResults
}

// result is a file that some runs have, nil for the others.
func (r *Runs) result(id, name string) (any, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	return read(run.file(name)), nil
}

// Edge is how the asset moved after a run's entry signals, without the signals one by one; nil for a run made before it
// was measured.
func (r *Runs) Edge(id string) (any, error) {
	found, err := r.result(id, edgeFile)
	if edge, is := found.(*pyjson.Object); is {
		edge.Delete("signals")
	}
	return found, err
}

// Moves are how the asset moved after each entry signal of a run, taken or not; none for a run that measured none.
func (r *Runs) Moves(id string) ([]*pyjson.Object, error) {
	found, err := r.result(id, edgeFile)
	edge, _ := found.(*pyjson.Object)
	return edge.Objects("signals"), err
}

// Reconciliation sets a replay of the signals WATA received beside its real positions; nil for any other run.
func (r *Runs) Reconciliation(id string) (any, error) { return r.result(id, reconciliationFile) }

// Checked pairs the trades of a model check with those of the recorded run it checks; nil for any other run.
func (r *Runs) Checked(id string) (any, error) { return r.result(id, reconciliation.ModelCheckFile) }

// Baseline is what the entries at random made of a run's days; nil for a run that made none.
func (r *Runs) Baseline(id string) (any, error) { return r.result(id, baselineFile) }

// SettingsOf are the settings a run was made with; none when they cannot be read.
func (r *Runs) SettingsOf(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	if made := run.settings(); made != nil {
		return made, nil
	}
	return &pyjson.Object{}, nil
}

// ToLive is a run whose settings may be applied to WATA: its name, and the file of its settings whole. Only a finished run
// of one combination has some: the combinations of a sweep each ran with other values, and a day on paper traded WATA's
// own of its night, which would only undo what changed since.
func (r *Runs) ToLive(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	request := run.request()
	if request.Get("kind") != "run" {
		return nil, refuse.NotPossiblef("A sweep's combinations each ran with their own values: make one a run of its own first")
	}
	if pyjson.Truthy(request.Get("paper")) {
		return nil, refuse.NotPossiblef("A day on paper traded WATA's settings of its night: there is nothing of its own to apply")
	}
	if run.state() != Done {
		return nil, refuse.NotPossiblef("Only a finished run's settings can be applied")
	}
	file := run.object(settingsFile)
	if file.In("settings") == nil {
		return nil, refuse.NotPossiblef("The settings this run was made with cannot be read")
	}
	return pyjson.Obj("id", id, "name", cmp.Or(request.Text("name"), id), "settings", file), nil
}

// keptFiles are what the pages work out of a run and keep beside its results.
var keptFiles = []string{propfirm.File, verdict.ResearchFile, autopsy.File, decompositionFile, SizesFile}

func checkKept(name string) error {
	if !slices.Contains(keptFiles, name) {
		return refuse.Invalidf("A run keeps no %s", name)
	}
	return nil
}

// Kept is one of them, nil while a run has none.
func (r *Runs) Kept(id, name string) (any, error) {
	if err := checkKept(name); err != nil {
		return nil, err
	}
	return r.result(id, name)
}

// Keep writes one of them.
func (r *Runs) Keep(id, name string, content any) error {
	if err := checkKept(name); err != nil {
		return err
	}
	run, err := r.folder(id)
	if err != nil {
		return err
	}
	return write(run.file(name), content)
}

// Changes are what is changed of what a run is called and of how it is kept, never of what was asked of it. What is nil
// stays as it is.
type Changes struct {
	Name      *string
	Tags      []string
	Favourite *bool
}

// Update names a run again, tags it, or puts it among the favourites, or out of them. A run made again on today's code
// keeps them all; one made from it does not take its favourite.
func (r *Runs) Update(id string, changes Changes) (*pyjson.Object, error) {
	if err := r.update(id, changes); err != nil {
		return nil, err
	}
	return r.Get(id)
}

func (r *Runs) update(id string, changes Changes) error {
	run, err := r.folder(id)
	if err != nil {
		return err
	}
	r.changing.Lock()
	defer r.changing.Unlock()
	request := run.request()
	if request == nil {
		return errUnread
	}
	if changes.Name != nil {
		name, err := checkText(*changes.Name, "The name", LongestName, true)
		if err != nil {
			return err
		}
		request.Set("name", name)
	}
	if changes.Tags != nil {
		tags, err := checkTags(changes.Tags)
		if err != nil {
			return err
		}
		request.Set("tags", tags)
	}
	if changes.Favourite != nil {
		if *changes.Favourite {
			request.Set("favourite", true)
		} else {
			request.Delete("favourite")
		}
	}
	return write(run.file(requestFile), request)
}

// Left is a run left out of what was asked of several, and why.
type Left struct{ ID, Reason string }

// Object is how a page reads it.
func (l Left) Object() *pyjson.Object { return pyjson.Obj("id", l.ID, "reason", l.Reason) }

// each does something to several runs, and says of those that were refused why.
func each(ids []string, do func(id string) error) (made []string, left []Left, err error) {
	made = []string{}
	for _, id := range ids {
		switch err := do(id); {
		case err == nil:
			made = append(made, id)
		case refuse.Is(err, refuse.NotFound), refuse.Is(err, refuse.NotPossible):
			left = append(left, Left{id, err.Error()})
		default:
			return nil, nil, err
		}
	}
	return made, left, nil
}

// SetFavourites puts several runs among the favourites, or out of them.
func (r *Runs) SetFavourites(ids []string, favourite bool) (changed []string, left []Left, err error) {
	return each(ids, func(id string) error {
		_, err := r.Update(id, Changes{Favourite: &favourite})
		return err
	})
}

// Delete removes a run that neither waits nor is made.
func (r *Runs) Delete(id string) error {
	run, err := r.folder(id)
	if err != nil {
		return err
	}
	if r.IsActive(id) {
		return refuse.NotPossiblef("Stop this backtest before removing it")
	}
	return os.RemoveAll(string(run))
}

// DeleteAll removes several.
func (r *Runs) DeleteAll(ids []string) (removed []string, left []Left, err error) {
	return each(ids, r.Delete)
}

// autopsied are the runs as an autopsy reads them.
type autopsied struct{ *Runs }

func (a autopsied) Request(id string) (*pyjson.Object, error)  { return a.RequestOf(id) }
func (a autopsied) Settings(id string) (*pyjson.Object, error) { return a.SettingsOf(id) }

func (a autopsied) State(id string) (string, error) {
	state, err := a.StateOf(id)
	return state.Text("state"), err
}

func (a autopsied) Kept(id, name string) *pyjson.Object {
	kept, _ := a.Runs.Kept(id, name) // a run that is gone is said by what is read next
	object, _ := kept.(*pyjson.Object)
	return object
}

func (a autopsied) Keep(id, name string, content *pyjson.Object) error {
	return a.Runs.Keep(id, name, content)
}

// Autopsy says what separated a finished run's winning trades from its losing ones, worked out once and kept. bars are the
// minutes of the asset its days are drawn on.
func (r *Runs) Autopsy(ctx context.Context, id string, bars autopsy.Bars) (*pyjson.Object, error) {
	return autopsy.Run(ctx, autopsied{r}, bars, r.journal, id)
}
