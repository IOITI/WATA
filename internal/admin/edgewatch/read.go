package edgewatch

import (
	"errors"

	"github.com/IOITI/wata/internal/pyjson"
)

// ReadModel reads a model as its file keeps it, written by either language.
func ReadModel(file *pyjson.Object) (*Model, error) {
	r := reader{}
	reference := r.object(file.Get("reference"))
	m := &Model{Usable: pyjson.Truthy(file.Get("usable")), Reference: Reference{
		Days: r.whole(reference.Get("days")), Trades: r.whole(reference.Get("trades")),
		PerDay: r.figure(reference.Get("per_day")), Mean: r.figure(reference.Get("mean")),
		SD: r.figure(reference.Get("sd")), T: r.figure(reference.Get("t")),
	}}
	m.RunID, _ = file.Get("run_id").(string)
	m.WhyNot, _ = file.Get("why_not").(string)
	m.Reference.Sample, _ = reference.Get("sample").(string)
	m.version, _ = pyjson.Whole(file.Get("version"))
	if reference.Has("mean_clipped") {
		clip := r.list(reference.Get("clip"))
		if len(clip) != 2 {
			return nil, errModel
		}
		d := &Drawn{
			ClipLow: r.figure(clip[0]), ClipHigh: r.figure(clip[1]), Mean: r.figure(reference.Get("mean_clipped")),
			SD: r.figure(reference.Get("sd_clipped")), RandomMean: r.figure(reference.Get("random_mean")),
			H1Mean: r.figure(reference.Get("h1_mean")), EdgeOverRandom: r.figure(reference.Get("edge_over_random")),
		}
		d.H1, _ = reference.Get("h1").(string)
		m.Reference.Drawn = d
	}
	if test, is := file.Get("test").(*pyjson.Object); is && test.Len() > 0 {
		detect := r.object(test.Get("detect"))
		m.Test = &Test{
			Alpha: r.number(test.Get("alpha")), H: r.number(test.Get("h")), Slope: r.number(test.Get("slope")),
			Middle: r.number(test.Get("middle")), TradesToTell: r.count(test.Get("trades_to_tell")),
			Median: r.count(detect.Get("median")), WithinHorizon: r.figure(detect.Get("within_horizon")),
			Followed: r.whole(detect.Get("followed")),
		}
	}
	if cone, is := file.Get("cone").(*pyjson.Object); is {
		m.Horizon = r.whole(file.Get("horizon"))
		m.Cone = &Cone{Cumulative: r.rows(cone.Get("cumulative")), Drawdown: r.rows(cone.Get("drawdown")),
			StreakAtLeast: r.rows(cone.Get("streak_at_least"))}
		for _, n := range r.list(cone.Get("n")) {
			m.Cone.N = append(m.Cone.N, r.whole(n))
		}
		points := len(m.Cone.N)
		if points == 0 || len(m.Cone.Cumulative) != points || len(m.Cone.Drawdown) != points ||
			len(m.Cone.StreakAtLeast) != points {
			return nil, errModel
		}
		for _, row := range append(append([][]float64{}, m.Cone.Cumulative...), m.Cone.Drawdown...) {
			if len(row) != len(levels) {
				return nil, errModel
			}
		}
	}
	// What a usable model is judged with.
	if r.wrong || m.Usable && (m.Cone == nil || m.Reference.Drawn == nil) ||
		m.Test != nil && (m.Reference.Drawn == nil || m.Reference.Drawn.ClipLow == nil || m.Reference.Drawn.ClipHigh == nil) {
		return nil, errModel
	}
	return m, nil
}

var errModel = errors.New("edgewatch: the file does not hold a model")

// reader takes values from a document, and remembers whether one was not of its kind.
type reader struct{ wrong bool }

func (r *reader) object(value any) *pyjson.Object {
	o, is := value.(*pyjson.Object)
	r.wrong = r.wrong || !is
	return o
}

func (r *reader) list(value any) []any {
	l, is := value.([]any)
	r.wrong = r.wrong || !is
	return l
}

func (r *reader) number(value any) float64 {
	x, is := pyjson.Number(value)
	r.wrong = r.wrong || !is
	return x
}

func (r *reader) figure(value any) *float64 {
	if value == nil {
		return nil
	}
	x := r.number(value)
	return &x
}

func (r *reader) whole(value any) int {
	n, is := pyjson.Whole(value)
	r.wrong = r.wrong || !is
	return int(n)
}

func (r *reader) count(value any) *int {
	if value == nil {
		return nil
	}
	n := r.whole(value)
	return &n
}

func (r *reader) rows(value any) [][]float64 {
	list := r.list(value)
	rows := make([][]float64, len(list))
	for i, row := range list {
		cells := r.list(row)
		rows[i] = make([]float64, len(cells))
		for j, cell := range cells {
			rows[i][j] = r.number(cell)
		}
	}
	return rows
}
