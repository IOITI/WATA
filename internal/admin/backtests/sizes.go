package backtests

import (
	"slices"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// MostSizes are those of a family, its base's own among them.
const MostSizes = 6

// SizesFile keeps beside a run what was counted of the bars of each size as they were asked for.
const SizesFile = "sizes.json"

// OtherSizes makes a finished run of a script again on bars of other sizes, a run for each: the same version of the script,
// inputs, alerts, days, settings, turbos, fills measured and draws at random. Each is an ordinary run, of a configuration of
// its own, that says which run it is another size of. They are taken together or not at all.
func (r *Runs) OtherSizes(id string, sizes []pine.Bars, by By) ([]*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	if err := r.checkRoomFor(len(sizes)); err != nil {
		return nil, err
	}
	from, request, file, err := r.asks(id)
	if err != nil {
		return nil, err
	}
	if err := from.sized(request); err != nil {
		return nil, err
	}
	made := make([]*pyjson.Object, 0, len(sizes))
	for _, size := range sizes {
		source := request.In("source").Clone()
		// It is no longer what the rule runs: it cannot be its reference.
		source.Delete("from_rule")
		source.Set("rule", source.In("rule").Clone().Set("bars", size.Object()))
		run := &draft{
			from: from, whole: true, settings: file,
			request: derived(request, "from_sweep").Set("name", nameOf(size.Label(), request, id)).Set("source", source).
				Set("chart", request.In("chart").Clone().Set("bars", size.Object())).Set("asked_at", r.stamp()).Set(sizesKey, id),
		}
		by.on(run.request)
		one, err := r.queue(run)
		if err != nil {
			return made, err
		}
		made = append(made, one)
	}
	return made, nil
}

// sized refuses a run that has no other sizes: only a script is run again on other bars.
func (f folder) sized(request *pyjson.Object) error {
	if err := f.madeByItself(request, "made again on other bars"); err != nil {
		return err
	}
	if pyjson.Truthy(request.Get("decomposes")) {
		return refuse.NotPossiblef("This run was made without the day's caps to take another apart: ask for the other sizes of that one")
	}
	if request.In("source").Get("kind") != pineSource {
		return refuse.NotPossiblef("Only a run of a Pine script has other bar sizes: the signals of the others were raised on the bars they had")
	}
	return nil
}

// Sized refuses a run that cannot be made again on bars of other sizes.
func (r *Runs) Sized(id string) error {
	from, request, _, err := r.asks(id)
	if err != nil {
		return err
	}
	return from.sized(request)
}

// BarsOf are those the script of a run ran on.
func BarsOf(request *pyjson.Object) (pine.Bars, error) {
	return pine.CheckBars(request.In("source").In("rule").Get("bars"))
}

// SizeNote is what the experiment journal says of one of them.
func SizeNote(run *pyjson.Object) string {
	request := run.In("request")
	return "bars of " + pytext.Str(labelOf(request)) + " of " + request.Text(sizesKey)
}

// Family is a run and the other bar sizes it was made on: the base first when it is still there, then the others in the
// order they were asked. Of several runs of one size, made again on newer code say, it is the newest that is done, else the
// newest. base is "" when the run they were made from is gone.
func (r *Runs) Family(id string) (base string, members []string, err error) {
	from, err := r.folder(id)
	if err != nil {
		return "", nil, err
	}
	of := r.familyOf(from)
	chosen := map[string]folder{}
	var order []string
	for _, run := range slices.Backward(r.newest()) { // the oldest first
		if r.familyOf(run) != of {
			continue
		}
		size := pytext.Str(labelOf(run.request()))
		if run.request().Get(sizesKey) == nil {
			size = ""
		}
		if held, is := chosen[size]; !is {
			order = append(order, size)
		} else if held.state() == Done && run.state() != Done {
			continue
		}
		chosen[size] = run
	}
	if held, is := chosen[""]; is {
		base, members = held.id(), []string{held.id()}
	}
	for _, size := range order {
		if size != "" {
			members = append(members, chosen[size].id())
		}
	}
	return base, members, nil
}

func labelOf(request *pyjson.Object) any {
	size, err := BarsOf(request)
	if err != nil {
		return nil
	}
	return size.Label()
}

// familyOf is the run that a family began with, as it was first made: a run made again on newer code stays of the family.
func (r *Runs) familyOf(run folder) string {
	if of := run.request().Text(sizesKey); of != "" {
		return r.firstMade(of)
	}
	return r.firstMade(run.id())
}

// firstMade is a run as it was made before it was made again on newer code, and again.
func (r *Runs) firstMade(of string) string {
	for range MostListed { // a chain that comes back on itself ends
		before, err := r.folder(of)
		if err != nil {
			return of
		}
		first := before.request().Text("remade_from")
		if first == "" {
			return of
		}
		of = first
	}
	return of
}
