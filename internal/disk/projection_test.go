package disk

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func TestTheDiskIsProjectedAsPythonDid(t *testing.T) {
	reference.Each(t, "projected", func(c struct {
		Samples, Current, Asked, Reporting string
		Horizons                           []int
		Sizes, Families, Paces, Retentions string
		LogCap                             int64 `json:"log_cap"`
		Refused, Projection                *string
	}) error {
		var kept []Kept
		list, err := pyjson.UnmarshalString(c.Samples)
		if err != nil {
			t.Fatal(err)
		}
		lines := ""
		for _, one := range list.([]any) {
			lines += written(one) + "\n"
		}
		kept = SamplesIn(lines)
		latest := kept[len(kept)-1].Sample

		sizes := Sizes(latest)
		said := &pyjson.Object{}
		for _, kind := range Kinds {
			var n any
			if found, is := sizes[kind.ID]; is {
				n = found
			}
			said.Set(kind.ID, n)
		}
		if got := written(said); got != c.Sizes {
			return reference.Different(written(latest), got, c.Sizes)
		}
		totals, families := FamilySizes(sizes), &pyjson.Object{}
		for _, family := range Families {
			families.Set(family, totals[family])
		}
		if got := written(families); got != c.Families {
			return reference.Different(written(latest), got, c.Families)
		}
		if got := LogCap(latest); got != c.LogCap {
			return reference.Different(written(latest), got, c.LogCap)
		}

		paces := Paces(kept, latest, pytime.DateOf(kept[len(kept)-1].At))
		paced := &pyjson.Object{}
		for _, kind := range Kinds {
			var perDay, from any
			if pace := paces[kind.ID]; pace.Known() {
				perDay, from = pace.PerDay, pace.From
			}
			paced.Set(kind.ID, pyjson.Obj("per_day", perDay, "from", from))
		}
		if got := written(paced); got != c.Paces {
			return reference.Different("the paces of "+c.Samples, got, c.Paces)
		}

		current := Retentions{}
		for name, value := range object(t, c.Current).All() {
			if slices.ContainsFunc(retentionNames(), func(one string) bool { return one == name }) {
				current[name], _ = pyjson.Whole(value)
			}
		}
		set, err := CheckedRetentions(object(t, c.Asked), current)
		refused := ""
		if err != nil {
			refused = err.Error()
		}
		want := ""
		if c.Refused != nil {
			want = *c.Refused
		}
		if refused != want {
			return reference.Different(c.Asked, refused, want)
		}
		if c.Refused != nil {
			return nil
		}
		if got := written(set.Object()); got != c.Retentions {
			return reference.Different(c.Current+c.Asked, got, c.Retentions)
		}
		levels := ThresholdsFrom(pyjson.Obj("reporting", object(t, c.Reporting)))
		projection, err := Project(kept, set, levels, c.Horizons, nil)
		if err != nil {
			return err
		}
		if got := written(projection); got != *c.Projection {
			return reference.Different("the projection of "+strconv.Itoa(len(kept))+" samples "+c.Asked, got, *c.Projection)
		}
		return nil
	})
}

func retentionNames() []string {
	var names []string
	for _, one := range retentions {
		names = append(names, one.name)
	}
	return names
}

func TestASlopeIsPythons(t *testing.T) {
	reference.Each(t, "slopes", func(c struct {
		At      []string
		Values  reference.Floats
		Least   reference.Float
		Slope   *reference.Float
		Written string
		Moment  []any
	}) error {
		values := c.Values.Values()
		points := make([]Point, len(c.At))
		for i := range c.At {
			at, _, read := Moment(c.At[i])
			if !read {
				t.Fatal(c.At[i])
			}
			points[i] = Point{at, values[i]}
		}
		got, known := PerDay(points, float64(c.Least))
		if known != (c.Slope != nil) || known && !c.Slope.Is(got) {
			return reference.Different(c.At[0], got, c.Slope)
		}
		at, placed, read := Moment(c.Written)
		if read != (c.Moment != nil) {
			return reference.Different(c.Written, read, c.Moment)
		}
		if read {
			want, _, _ := Moment(c.Moment[0])
			if !at.Equal(want) || placed != c.Moment[1] {
				return reference.Different(c.Written, []any{at, placed}, c.Moment)
			}
		}
		return nil
	})
}

func TestNothingIsProjectedWithoutASample(t *testing.T) {
	if _, err := Project(nil, Retentions{}, ThresholdsFrom(nil), Horizons, nil); err == nil || err.Error() != "No sample of the disk yet" {
		t.Error(err)
	}
}

func TestSamplesAreReadFromWhatAStopCut(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, SamplesFile)
	text := "{\"at\": \"2026-11-20T09:00:00+00:00\", \"n\": 2}\r\n{\"at\": \"2026-11-20T08:00:00Z\", \"n\": 1}\r{\"at\": \"2026-11-20T09:30:00Z\", \"n\": 3}\n" +
		"[1]\n{\"at\": \"never\"}\n{}\n\n{\"at\": \"2026-11-20T10:0"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	kept := ReadSamples(path)
	if len(kept) != 3 || written(kept[0].Sample.Get("n")) != "1" || written(kept[1].Sample.Get("n")) != "2" {
		t.Error(len(kept))
	}
	if ReadSamples(folder+"/none") != nil || ReadLatest(folder+"/none") != nil || ReadLatest(path) != nil {
		t.Error("what cannot be read is nothing")
	}
}
