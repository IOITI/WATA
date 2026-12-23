package history

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// monday is 12 October 2026, 00:00:00 UTC.
const monday = 1_791_763_200

const aDay = 86_400

// packed writes the files of a question in a folder of the test, as Python did in its own.
func packed(t *testing.T, files map[string]string) string {
	t.Helper()
	folder := t.TempDir()
	for name, text := range files {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		content := []byte(text)
		if strings.HasSuffix(name, suffix) {
			var out bytes.Buffer
			w := gzip.NewWriter(&out)
			if _, err := w.Write(content); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			content = out.Bytes()
		}
		if err := os.WriteFile(path, content, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

// said writes rows as the questions do: each figure as Python writes it, "-" for one that is missing.
func said(rows bars.Rows) string {
	lines := make([]string, rows.Len())
	for i := range lines {
		words := []string{strconv.FormatInt(rows.Start[i], 10)}
		for _, side := range []bars.OHLC{rows.Bid.At(i), rows.Ask.At(i)} {
			for _, price := range []float64{side.Open, side.High, side.Low, side.Close} {
				word := pynum.Repr(price)
				if bars.IsMissing(price) {
					word = "-"
				}
				words = append(words, word)
			}
		}
		lines[i] = strings.Join(append(words, strconv.FormatInt(rows.Updates[i], 10)), " ")
	}
	return strings.Join(lines, ";")
}

// refused is what a reading was refused for, without the kind of Python's error, which Go has none of.
func refused(err error, folder string) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "missing"
	}
	return strings.ReplaceAll(err.Error(), folder, "<folder>")
}

func withoutKind(refusal string) string {
	if _, words, found := strings.Cut(refusal, "Error: "); found {
		return words
	}
	return strings.TrimPrefix(refusal, "SeveralInstruments: ")
}

func TestTheBarsOfAnIndexAreReadAsPythonReadsThem(t *testing.T) {
	type question struct {
		Files     map[string]string `json:"files"`
		Location  string            `json:"location"`
		AssetType *string           `json:"asset_type"`
		Start     int64             `json:"start"`
		End       int64             `json:"end"`
		Want      string            `json:"want"`
		Error     string            `json:"error"`
	}
	reference.Each(t, "index", func(c question) error {
		folder := packed(t, c.Files)
		x := Index{Location: filepath.Join(folder, c.Location), Name: "us100"}
		if c.AssetType != nil {
			x.AssetType = *c.AssetType
		}
		rows, err := x.Bars(c.Start, c.End)
		if got := refused(err, folder); got != withoutKind(c.Error) {
			return reference.Different(fmt.Sprintf("%+v", c), got, c.Error)
		}
		if got := said(rows); got != c.Want {
			return reference.Different(fmt.Sprintf("%+v", c), got, c.Want)
		}
		return nil
	})
}

func TestTheDaysFetchedAreReadAsPythonReadsThem(t *testing.T) {
	type ask struct {
		Label string `json:"label"`
		Start int64  `json:"start"`
		End   int64  `json:"end"`
		Want  string `json:"want"`
		Error string `json:"error"`
	}
	type question struct {
		Files map[string]string `json:"files"`
		Asks  []ask             `json:"asks"`
	}
	reference.Each(t, "dukascopy", func(c question) error {
		folder := packed(t, c.Files)
		d := NewDukascopy(folder)
		for i, ask := range c.Asks {
			rows, err := d.Bars(ask.Label, ask.Start, ask.End)
			if got := refused(err, folder); got != withoutKind(ask.Error) {
				return reference.Different(fmt.Sprintf("ask %d of %+v", i, c), got, ask.Error)
			}
			if got := said(rows); got != ask.Want {
				return reference.Different(fmt.Sprintf("ask %d of %+v", i, c), got, ask.Want)
			}
		}
		return nil
	})
}

func TestTheAssetsKeptInFilesAreReadAsPythonReadsThem(t *testing.T) {
	type recording struct {
		Rows     string `json:"rows"`
		Said     *int   `json:"said"`
		Decimals int    `json:"decimals"`
	}
	type ask struct {
		Kept     bool       `json:"kept"`
		Provider string     `json:"provider"`
		Key      string     `json:"key"`
		Start    int64      `json:"start"`
		End      int64      `json:"end"`
		Want     *recording `json:"want"`
		Error    string     `json:"error"`
	}
	type question struct {
		Files map[string]string `json:"files"`
		Asks  []ask             `json:"asks"`
	}
	reference.Each(t, "assets", func(c question) error {
		folder := packed(t, c.Files)
		assets := map[bool]*Assets{
			true:  NewAssets(NewDukascopy(folder), nil, NewFiles(folder)),
			false: NewAssets(NewDukascopy(folder), nil, nil),
		}
		for i, ask := range c.Asks {
			found, err := assets[ask.Kept].Bars(t.Context(), ask.Provider, ask.Key, ask.Start, ask.End)
			if got := refused(err, folder); got != withoutKind(ask.Error) {
				return reference.Different(fmt.Sprintf("ask %d of %+v", i, c), got, ask.Error)
			}
			if ask.Want == nil {
				continue
			}
			got := recording{Rows: said(found.Rows), Said: found.Said, Decimals: found.Decimals()}
			if got.Rows != ask.Want.Rows || got.Decimals != ask.Want.Decimals || (got.Said == nil) != (ask.Want.Said == nil) ||
				got.Said != nil && *got.Said != *ask.Want.Said {
				return reference.Different(fmt.Sprintf("ask %d of %+v", i, c), got, *ask.Want)
			}
		}
		return nil
	})
}

// zulu writes a moment as the files do.
func zulu(moment int64) string { return time.Unix(moment, 0).UTC().Format(pytime.Zulu) }

// aFile is the text of a file of the index's bars, each at a moment and a price.
func aFile(at int64, prices ...float64) string {
	var text strings.Builder
	text.WriteString("ts,role,indice,asset_type,uic,bid_open,bid_high,bid_low,bid_close,updates\n")
	for i, x := range prices {
		fmt.Fprintf(&text, "%s,underlying,us100,CfdOnIndex,1,%[2]v,%[2]v,%[2]v,%[2]v,1\n", zulu(at+int64(i)*bars.Seconds), x)
	}
	return text.String()
}

func TestADayFetchedAgainIsReadAgain(t *testing.T) {
	const name = "dukascopy/bars/us100/2026-10-12.csv.gz"
	folder := packed(t, map[string]string{name: aFile(monday, 100, 101)})
	d := NewDukascopy(folder)
	if rows, err := d.Bars("us100", monday, monday+aDay); err != nil || rows.Len() != 2 {
		t.Fatalf("%d bars, %v", rows.Len(), err)
	}
	again := packed(t, map[string]string{name: aFile(monday, 200, 201, 202)})
	if err := os.Rename(filepath.Join(again, name), filepath.Join(folder, name)); err != nil {
		t.Fatal(err)
	}
	if rows, err := d.Bars("us100", monday, monday+aDay); err != nil || rows.Len() != 3 || rows.Bid.Open[0] != 200 {
		t.Errorf("the bars are still %+v (%v)", rows, err)
	}
}

func TestAMonthOfDaysIsRememberedAndNoMore(t *testing.T) {
	files := map[string]string{}
	for i := range int64(daysRemembered + 9) {
		files["dukascopy/bars/us100/"+zulu(monday + i*aDay)[:10]+suffix] = aFile(monday+i*aDay, float64(i))
	}
	d := NewDukascopy(packed(t, files))
	for range 2 {
		rows, err := d.Bars("us100", monday, monday+int64(len(files))*aDay)
		if err != nil || rows.Len() != len(files) {
			t.Fatalf("%d bars, %v", rows.Len(), err)
		}
		if len(d.days) != daysRemembered {
			t.Errorf("%d days are remembered", len(d.days))
		}
	}
	// The day read last is the last to be forgotten.
	if _, err := d.Bars("us100", monday+9*aDay, monday+10*aDay); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Bars("us100", monday, monday+aDay); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(d.days, func(one day) bool { return one.bars.Start[0] == monday+9*aDay }) {
		t.Error("the day read last was forgotten before the others")
	}
	// What was handed out of a day is never written over by what comes after it.
	first, _ := d.Bars("us100", monday+39*aDay, monday+40*aDay)
	second, _ := d.Bars("us100", monday+39*aDay, monday+41*aDay)
	second.Bid.Open[0] = -1
	if first.Append(second); first.Len() != 2 {
		t.Errorf("%d bars", first.Len())
	}
}

var _ Database = (*postgres.DB)(nil)

// aDatabase answers as WATA's, from what a test gives it.
type aDatabase struct {
	asked []string
	fails error
}

func (d *aDatabase) CapitalAsset(_ context.Context, epic string) (postgres.CapitalAsset, bool, error) {
	d.asked = append(d.asked, epic)
	switch epic {
	case "US100":
		return postgres.CapitalAsset{ID: 5, Decimals: new(1)}, true, d.fails
	case "GOLD":
		return postgres.CapitalAsset{ID: 6}, true, d.fails // Capital.com did not say its decimals
	}
	return postgres.CapitalAsset{}, false, d.fails
}

func (d *aDatabase) CapitalBars(_ context.Context, instrument int64, from, until time.Time) (bars.Rows, error) {
	return d.bars("capital", instrument, from, until)
}

func (d *aDatabase) RecorderBars(_ context.Context, instrument int64, from, until time.Time) (bars.Rows, error) {
	return d.bars("saxo", instrument, from, until)
}

func (d *aDatabase) bars(table string, instrument int64, from, until time.Time) (bars.Rows, error) {
	d.asked = append(d.asked, fmt.Sprint(table, " ", instrument, " ", from.Unix(), " ", until.Unix()))
	var rows bars.Rows
	price := bars.OHLC{Open: 8.4, High: 8.4, Low: 8.4, Close: 8.4}
	rows.Add(from.Unix(), price, price, 1)
	return rows, d.fails
}

func TestTheDatabaseIsReadBeforeTheFiles(t *testing.T) {
	db := &aDatabase{}
	assets := NewAssets(NewDukascopy(t.TempDir()), db, NewFiles(t.TempDir()))
	for range 2 {
		found, err := assets.Bars(t.Context(), "capital", "US100", 10, 30)
		if err != nil || found.Len() != 1 || found.Decimals() != 1 {
			t.Errorf("of the feed: %+v, %v", found, err)
		}
	}
	if found, err := assets.Bars(t.Context(), "saxo", "7", 10, 30); err != nil || found.Said != nil || found.Decimals() != 2 {
		t.Errorf("of the recorder: %+v, %v", found, err)
	}
	if want := "US100, capital 5 10 30, capital 5 10 30, saxo 7 10 30"; strings.Join(db.asked, ", ") != want {
		t.Errorf("it was asked %s, not %s", strings.Join(db.asked, ", "), want)
	}
	if found, err := assets.Bars(t.Context(), "capital", "GOLD", 10, 30); err != nil || found.Said != nil || found.Decimals() != 2 {
		t.Errorf("an instrument whose decimals are not known: %+v, %v", found, err)
	}
	if _, err := assets.Bars(t.Context(), "capital", "OIL", 10, 30); err == nil || err.Error() != "The Capital.com feed has not recorded OIL" {
		t.Errorf("an instrument that is not recorded: %v", err)
	}
	db.fails = errors.New("gone")
	for _, one := range [][2]string{{"capital", "DE40"}, {"capital", "US100"}, {"saxo", "7"}} {
		if _, err := assets.Bars(t.Context(), one[0], one[1], 10, 30); !errors.Is(err, db.fails) {
			t.Errorf("%s with no database behind: %v", one, err)
		}
	}
}

func TestOnlyTheDaysOfThePeriodAreOpened(t *testing.T) {
	folder := packed(t, map[string]string{"2026-10-09.csv.gz": aFile(monday-3*aDay, 1), "2026-10-12.csv.gz": aFile(monday, 2)})
	if err := os.WriteFile(filepath.Join(folder, "2026-10-13.csv.gz"), []byte("not gzip"), 0o666); err != nil {
		t.Fatal(err)
	}
	if rows, err := (Index{Location: folder, Name: "us100"}).Bars(monday, monday+aDay); err != nil || rows.Len() != 1 || rows.Bid.Open[0] != 2 {
		t.Errorf("%+v, %v", rows, err)
	}
}

func TestAFileThatIsNoneOfOursIsSaid(t *testing.T) {
	const name = "2026-10-12.csv.gz"
	good := aFile(monday, 123)
	for what, text := range map[string]string{
		"a price":     strings.Replace(good, "123,", "a lot,", 1),
		"a moment":    strings.Replace(good, "T00:00:00Z", " 00:00:00Z", 1),
		"a month":     strings.Replace(good, "2026-10-", "2026-13-", 1),
		"updates":     strings.Replace(good, ",1\n", ",many\n", 1),
		"a quotation": strings.Replace(good, "us100", "us\"100", 1),
	} {
		if rows, err := (Index{Location: packed(t, map[string]string{name: text}), Name: "us100"}).Bars(monday, monday+aDay); err == nil {
			t.Errorf("%s that cannot be read gives %+v", what, rows)
		}
	}
	folder := packed(t, map[string]string{"empty.csv.gz": ""})
	if rows, err := (Index{Location: folder, Name: "us100"}).Bars(monday, monday+aDay); err != nil || rows.Len() != 0 {
		t.Errorf("a file without a line gives %+v, %v", rows, err)
	}
	if err := os.WriteFile(filepath.Join(folder, name), []byte("not gzip"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := (Index{Location: folder, Name: "us100"}).Bars(monday, monday+aDay); err == nil {
		t.Error("a file that is not packed is read")
	}
}

func TestTheDaysFetchedOfALabel(t *testing.T) {
	prices := packed(t, map[string]string{
		"dukascopy/bars/us100/2026-10-13.csv.gz": "", "dukascopy/bars/us100/20261012.csv.gz": "", "dukascopy/bars/us100/2026-10-14.csv.gz.part": "",
		"dukascopy/bars/us100/export.csv.gz": "", "dukascopy/bars/us100/notes.txt": "",
	})
	days := NewDukascopy(prices).Days("us100")
	if said := fmt.Sprint(days); said != "[2026-10-12 2026-10-13]" {
		t.Errorf("the days fetched are %s", said)
	}
	if days := NewDukascopy(prices).Days("us500"); len(days) > 0 {
		t.Errorf("days of a label never fetched: %v", days)
	}
}
