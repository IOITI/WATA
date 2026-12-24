package daykind_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// said is a value as the questions keep Python's: its JSON, the digest of it when long.
func said(value any) string {
	text := string(pyjson.MustMarshal(value, pyjson.Style{}))
	if len(text) <= 3000 {
		return text
	}
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func read(text string) any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		panic(err)
	}
	return value
}

func same(asked, got, want string) error {
	if got != want {
		return reference.Different(asked, got, want)
	}
	return nil
}

func day(text string) pytime.Date {
	found, err := pytime.ParseDate(text)
	if err != nil {
		panic(err)
	}
	return found
}

func objects(windows []daykind.Window) []any {
	found := make([]any, len(windows))
	for i, w := range windows {
		found[i] = w.Object()
	}
	return found
}

func TestWindows(t *testing.T) {
	reference.Each(t, "windows", func(c struct {
		Written, Day, Answer string
		Early                reference.Float
	}) error {
		got := func() string {
			found, err := daykind.CheckedWindows(read(c.Written))
			if daykind.IsBadSettings(err) {
				return "bad: " + err.Error()
			} else if err != nil {
				return "error: " + err.Error()
			}
			bounds := make([]any, len(found))
			for i, w := range found {
				start, end, is, err := w.Bounds(day(c.Day), float64(c.Early))
				if err != nil {
					return "error: " + err.Error()
				}
				if is {
					bounds[i] = []float64{start, end}
				}
			}
			return said(pyjson.Obj("windows", objects(found), "digest", daykind.WindowsDigest(found), "bounds", bounds))
		}()
		return same(c.Written+" "+c.Day, got, c.Answer)
	})
}

func TestThresholds(t *testing.T) {
	reference.Each(t, "thresholds", func(c struct{ Written, Answer string }) error {
		found, err := daykind.CheckedThresholds(read(c.Written))
		if err != nil {
			return same(c.Written, "bad: "+err.Error(), c.Answer)
		}
		return same(c.Written, said([]any{found, daykind.ThresholdsOf(found)}), c.Answer)
	})
}

// barsOf makes the bars of a recipe as the question's Python does.
func barsOf(recipe []any, start int64) []daykind.Bar {
	var rows rowsOf
	for _, one := range recipe {
		rows.add(one.([]any), start)
	}
	return daykind.MidBars(rows.Rows)
}

func TestSession(t *testing.T) {
	reference.Each(t, "session", func(c struct {
		Day, Windows, Recipe, Previous, US, Answer string
		Start                                      int64
		Early                                      reference.Float
		Upto                                       *reference.Float
	}) error {
		var windows []daykind.Window
		for _, one := range read(c.Windows).([]any) {
			o := one.(*pyjson.Object)
			windows = append(windows, daykind.Window{
				Name: o.Text("name"), Label: o.Text("label"), Start: o.Text("start"), End: o.Text("end"),
				Timezone: o.Text("timezone"), EndTimezone: o.Text("end_timezone"),
			})
		}
		found := barsOf(read(c.Recipe).([]any), c.Start)
		previous, _ := read(c.Previous).(*pyjson.Object)
		session := daykind.Session{
			Day: day(c.Day), Windows: windows, Previous: previous, US: c.US, EarlyClose: float64(c.Early), Upto: (*float64)(c.Upto),
		}
		entry, err := session.Entry(found)
		if err != nil {
			return err
		}
		start, end, _, err := windows[0].Bounds(session.Day, 0)
		if err != nil {
			return err
		}
		line := []any{}
		for i, p := range daykind.AverageLine(found, start, end) {
			if i%17 == 0 {
				line = append(line, []any{p.T, p.Price})
			}
		}
		upto := float64(c.Start)
		if c.Upto != nil && float64(*c.Upto) != 0 {
			upto = float64(*c.Upto)
		}
		of, err := daykind.SessionOf(float64(c.Start), windows[0].Timezone)
		if err != nil {
			return err
		}
		us := []any{daykind.USOpen(session.Day), daykind.USClose(session.Day, float64(c.Early)), daykind.UTCISO(upto), of.String()}
		return same(c.Day+" "+c.Windows, said(pyjson.Obj("entry", entry, "line", line, "us", us)), c.Answer)
	})
}

func TestHistory(t *testing.T) {
	reference.Each(t, "history", func(c struct {
		Sessions, Thresholds, Seed           string
		Coverage                             reference.Float
		Rows, Frequencies, Suggested         string
		Vectors, Looks, Skills, Early, Twins string
	}) error {
		var sessions []daykind.Kept
		for _, one := range read(c.Sessions).([]any) {
			pair := one.([]any)
			sessions = append(sessions, daykind.Kept{Day: day(pair[0].(string)), Entry: pair[1].(*pyjson.Object)})
		}
		overrides, err := daykind.CheckedThresholds(read(c.Thresholds))
		if err != nil {
			return err
		}
		thresholds := daykind.ThresholdsOf(overrides)
		var seed []float64
		for _, value := range read(c.Seed).([]any) {
			x, _ := pyjson.Number(value)
			seed = append(seed, x)
		}
		rows := daykind.Rows(sessions, "w", thresholds, seed, float64(c.Coverage))
		for place, row := range rows {
			row.Set("borrowed", place%7 == 3)
		}
		pairs := map[int][]daykind.Pair{}
		looks, skills := &pyjson.Object{}, &pyjson.Object{}
		judged := map[int]*pyjson.Object{}
		for _, minutes := range []int{30, 60} {
			pairs[minutes] = daykind.Looks(rows, minutes, thresholds, float64(c.Coverage))
			said := []any{}
			for _, p := range pairs[minutes] {
				said = append(said, pyjson.Obj("day", p.Day, "look", pyjson.OrNull(orNone(p.Look)),
					"final", pyjson.OrNull(orNone(p.Final)), "borrowed", p.Borrowed))
			}
			looks.Set(fmt.Sprint(minutes), said)
			judged[minutes] = daykind.Skills(pairs[minutes])
			skills.Set(fmt.Sprint(minutes), judged[minutes])
		}
		days := []string{rows[0].Text("day"), rows[len(rows)/2].Text("day"), rows[len(rows)-1].Text("day"), "2000-01-03"}
		vectors := []any{}
		for _, row := range rows {
			if pyjson.Truthy(row.Get("features")) {
				vectors = append(vectors, daykind.Vector(row))
			}
		}
		early := []any{}
		for _, d := range days {
			early = append(early, daykind.EarlyOf(pairs, d, nil))
		}
		ways := []any{}
		for _, way := range []string{daykind.Whole, daykind.Start} {
			known := map[string]*pyjson.Object{}
			kept := &pyjson.Object{}
			if way == daykind.Whole {
				for _, row := range rows {
					figures := daykind.WholeFigures(row)
					known[row.Text("day")] = figures
					kept.Set(row.Text("day"), pyjson.OrNull(orNone(figures)))
				}
			} else {
				known = daykind.StartFigures(rows, pairs[30], 30)
				for _, row := range rows {
					if figures, is := known[row.Text("day")]; is {
						kept.Set(row.Text("day"), figures)
					}
				}
			}
			var typed []daykind.Figures
			var stray *pyjson.Object
			for _, row := range rows {
				if pyjson.Truthy(row.Get("type")) {
					typed = append(typed, daykind.Figures{Day: row.Text("day"), Figures: known[row.Text("day")]})
				} else if stray == nil && known[row.Text("day")].Len() > 0 {
					stray = known[row.Text("day")]
				}
			}
			ready := daykind.Prepare(typed, way)
			scored := []string{}
			for d := range ready.Scored {
				scored = append(scored, d)
			}
			slices.Sort(scored)
			nearest := []any{}
			for _, d := range days {
				nearest = append(nearest, ready.Nearest(d, nil))
			}
			var strayed any
			if stray != nil {
				strayed = ready.Nearest(days[1], stray)
			}
			ways = append(ways, []any{kept, scored, nearest, strayed})
		}
		var suggested any
		if found := daykind.Suggested(rows); found != nil {
			suggested = found
		}
		asked := fmt.Sprintf("%d sessions, thresholds %s, seed %s", len(sessions), c.Thresholds, c.Seed)
		var wrong []string
		for _, part := range []struct{ name, got, want string }{
			{"rows", said(rows), c.Rows}, {"frequencies", said(daykind.Frequencies(rows)), c.Frequencies},
			{"suggested", said(suggested), c.Suggested}, {"vectors", said(vectors), c.Vectors},
			{"looks", said(looks), c.Looks}, {"skills", said(skills), c.Skills}, {"early", said(early), c.Early},
			{"twins", said(ways), c.Twins},
		} {
			if part.got != part.want {
				wrong = append(wrong, part.name+": "+reference.Different("", part.got, part.want).Error())
			}
		}
		if len(wrong) > 0 {
			return fmt.Errorf("%s: %s", asked, strings.Join(wrong, "\n"))
		}
		return nil
	})
}

func orNone(o *pyjson.Object) **pyjson.Object {
	if o == nil {
		return nil
	}
	return &o
}

func TestSigns(t *testing.T) {
	reference.Each(t, "signs", func(c struct {
		Better, Worse int
		P             reference.Float
	}) error {
		if got := daykind.SignTest(c.Better, c.Worse); !c.P.Is(got) {
			return reference.Different(fmt.Sprint(c.Better, c.Worse), got, float64(c.P))
		}
		return nil
	})
}

func TestSuggested(t *testing.T) {
	reference.Each(t, "suggested", func(c struct{ Rows, Answer string }) error {
		var rows []*pyjson.Object
		for _, row := range read(c.Rows).([]any) {
			rows = append(rows, row.(*pyjson.Object))
		}
		var found any
		if suggested := daykind.Suggested(rows); suggested != nil {
			found = suggested
		}
		return same(c.Rows[:100], said(found), c.Answer)
	})
}

func TestDefaults(t *testing.T) {
	reference.Each(t, "defaults", func(c struct {
		Zone, Day, Answer string
		Start, End        int
	}) error {
		windows := daykind.DefaultWindows(c.Zone, c.Start, c.End)
		bounds := []any{}
		for _, w := range windows {
			start, end, is, err := w.Bounds(day(c.Day), 0)
			if err != nil {
				return err
			}
			var found any
			if is {
				found = []float64{start, end}
			}
			bounds = append(bounds, found)
		}
		got := pyjson.Obj("windows", objects(windows), "bounds", bounds, "session", daykind.IsSession(day(c.Day)))
		return same(c.Zone+" "+c.Day, said(got), c.Answer)
	})
}
