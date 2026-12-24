package pytime

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/IOITI/wata/internal/reference"
)

// answer is what Python gave: want, or error with its words, or refused alone where its words changed after 3.12.
type answer struct {
	Text    string          `json:"text"`
	Format  string          `json:"format"`
	Want    json.RawMessage `json:"want"`
	Error   string          `json:"error"`
	Refused bool            `json:"refused"`
}

// holds compares what Go gave, written as the answer is, or its refusal.
func (c answer) holds(got any, err error) error {
	asked := fmt.Sprintf("%q", c.Text)
	if c.Format != "" {
		asked += " as " + c.Format
	}
	if err != nil {
		if c.Refused || c.Error == "ValueError: "+err.Error() {
			return nil
		}
		return reference.Different(asked, err, c.Error+string(c.Want))
	}
	text, err := json.Marshal(got)
	if err != nil {
		return err
	}
	if want := strings.ReplaceAll(string(c.Want), `", "`, `","`); string(text) != want {
		return reference.Different(asked, string(text), want+c.Error+fmt.Sprintf(" (refused: %v)", c.Refused))
	}
	return nil
}

func written(t time.Time, aware bool) string {
	if !aware {
		return ISONaive(t)
	}
	return ISO(t)
}

func TestDaysAreReadAsPythonReadsThem(t *testing.T) {
	for _, name := range []string{"days", "odd_days"} {
		reference.Each(t, name, func(c answer) error {
			day, err := ParseDate(c.Text)
			return c.holds(day.String(), err)
		})
	}
}

func TestMomentsAreReadAsPythonReadsThem(t *testing.T) {
	type moment struct {
		Text    string `json:"text"`
		Want    []any  `json:"want"`
		Error   string `json:"error"`
		Refused bool   `json:"refused"`
	}
	reference.Each(t, "moments", func(c moment) error {
		read, aware, err := Parse(c.Text)
		if c.Want == nil || err != nil {
			return answer{Text: c.Text, Error: c.Error, Refused: c.Refused, Want: fmt.Append(nil, c.Want)}.holds(written(read, aware), err)
		}
		var seconds reference.Float
		if err := json.Unmarshal(fmt.Appendf(nil, "%q", c.Want[2]), &seconds); err != nil {
			return err
		}
		if written(read, aware) != c.Want[0] || aware != c.Want[1] || !seconds.Is(Timestamp(read)) {
			return reference.Different(fmt.Sprintf("%q", c.Text), []any{written(read, aware), aware, Timestamp(read)}, c.Want)
		}
		return nil
	})
	for _, name := range []string{"out_of_range", "odd_moments"} {
		reference.Each(t, name, func(c answer) error {
			read, aware, err := Parse(c.Text)
			return c.holds(written(read, aware), err)
		})
	}
}

func TestMomentsAreWrittenAsPythonWritesThem(t *testing.T) {
	type moment struct {
		Seconds    reference.Float `json:"seconds"`
		Zone       string          `json:"zone"`
		ISO        string          `json:"iso"`
		ISOSeconds string          `json:"iso_seconds"`
		Naive      string          `json:"naive"`
		Text       string          `json:"text"`
		Timestamp  reference.Float `json:"timestamp"`
		Day        string          `json:"day"`
		Weekday    int             `json:"weekday"`
		Zulu       string          `json:"zulu"`
	}
	reference.Each(t, "written", func(c moment) error {
		at := FromTimestamp(float64(c.Seconds), zone(t, c.Zone))
		for _, one := range []struct{ name, got, want string }{
			{"isoformat()", ISO(at), c.ISO}, {"isoformat(seconds)", ISOSeconds(at), c.ISOSeconds}, {"without its zone", ISONaive(at), c.Naive},
			{"str", Text(at), c.Text}, {"day", DateOf(at).String(), c.Day}, {"in UTC", at.UTC().Format(Zulu), c.Zulu},
		} {
			if one.got != one.want {
				return reference.Different(fmt.Sprintf("%v in %s, %s", float64(c.Seconds), c.Zone, one.name), one.got, one.want)
			}
		}
		if got := Timestamp(at); !c.Timestamp.Is(got) {
			return reference.Different(fmt.Sprintf("the timestamp of %s", c.ISO), got, c.Timestamp)
		}
		if got := (int(DateOf(at).Weekday()) + 6) % 7; got != c.Weekday {
			return reference.Different("the weekday of "+c.ISO, got, c.Weekday)
		}
		return nil
	})
}

func TestTheClocksOfACityAreReadAsPythonReadsThem(t *testing.T) {
	type clock struct {
		Day      string `json:"day"`
		Hour     int    `json:"hour"`
		Minute   int    `json:"minute"`
		Second   int    `json:"second"`
		Zone     string `json:"zone"`
		ZoneInfo int64  `json:"zoneinfo"`
		Pytz     int64  `json:"pytz"`
	}
	reference.Each(t, "clocks", func(c clock) error {
		day, err := ParseDate(c.Day)
		if err != nil {
			return err
		}
		asked := fmt.Sprintf("%s %02d:%02d:%02d in %s", c.Day, c.Hour, c.Minute, c.Second, c.Zone)
		if got := day.At(c.Hour, c.Minute, c.Second, zone(t, c.Zone)).Unix(); got != c.ZoneInfo {
			return reference.Different(asked+" (zoneinfo)", got, c.ZoneInfo)
		}
		if got := day.Localize(c.Hour, c.Minute, c.Second, zone(t, c.Zone)).Unix(); got != c.Pytz {
			return reference.Different(asked+" (pytz)", got, c.Pytz)
		}
		return nil
	})
}

func TestAFormatIsReadAsPythonReadsIt(t *testing.T) {
	for _, name := range []string{"formats", "odd_formats"} {
		reference.Each(t, name, func(c answer) error {
			read, err := Strptime(c.Text, c.Format)
			return c.holds(ISONaive(read), err)
		})
	}
}

func TestDaysAreCounted(t *testing.T) {
	friday := NewDate(2026, time.December, 25)
	if monday := friday.Add(3); monday.String() != "2026-12-28" || monday.Sub(friday) != 3 || !friday.Before(monday) || !monday.After(friday) {
		t.Errorf("three days after Christmas: %v", monday)
	}
	if friday.Weekend() || !friday.Add(1).Weekend() || !friday.Add(2).Weekend() {
		t.Error("the weekend is not Saturday and Sunday")
	}
	if NewDate(1969, time.December, 31) != DateOf(time.Unix(-1, 0).UTC()) {
		t.Error("the day before 1970 is not the day before 1970")
	}
	if friday.Compare(friday) != 0 || friday.Compare(friday.Add(1)) != -1 || friday.Compare(friday.Add(-1)) != 1 {
		t.Error("days are not in order")
	}
}

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	found, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheZonesArePytzs(t *testing.T) {
	type name struct {
		Name string `json:"name"`
		Is   bool   `json:"is"`
	}
	kept := 0
	reference.Each(t, "zones", func(c name) error {
		zone, err := Zone(c.Name)
		if (err == nil) != c.Is {
			return reference.Different(c.Name, err, c.Is)
		}
		if c.Is && !strings.EqualFold(zone.String(), c.Name) {
			return reference.Different(c.Name, zone, c.Name)
		}
		if c.Is && zone.String() == c.Name {
			kept++
		}
		return nil
	})
	if kept != len(zones()) {
		t.Errorf("zones.txt holds %d names, and pytz %d", len(zones()), kept)
	}
	defer func() {
		if recover() == nil {
			t.Error("a zone the code gives wrong is not a mistake said")
		}
	}()
	MustZone("Nowhere/Nothing")
}

// What Python says of these file times.
func TestAFilesTimeAsPythonSaysIt(t *testing.T) {
	for nanoseconds, want := range map[int]string{
		123456789: "2026-01-02T03:04:05.123457+00:00",
		123456000: "2026-01-02T03:04:05.123456+00:00",
		999999999: "2026-01-02T03:04:06+00:00",
		0:         "2026-01-02T03:04:05+00:00",
	} {
		if said := ISO(Modified(time.Date(2026, 1, 2, 3, 4, 5, nanoseconds, time.UTC))); said != want {
			t.Errorf("%d ns: %s, not %s", nanoseconds, said, want)
		}
	}
}
