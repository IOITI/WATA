package recorded

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

// Files are recorded days kept in files, a test's or a few days' worth: saxo/*.csv.gz in the columns wataprices writes,
// an instrument_id beside them or not, and saxo/coverage-<day>.csv when the recorder's own account of a day is known.
type Files struct {
	root     string
	read     bool
	rows     []fileRow
	listened map[int64]bool
}

type fileRow struct {
	turbo  Turbo
	known  bool // its level and its direction are there
	indice string
	bar    Bar
}

// NewFiles are the days kept under a folder. They are read once, as the first day is asked for.
func NewFiles(root string) *Files { return &Files{root: root} }

// Day is a day of an index's turbos.
func (f *Files) Day(_ context.Context, indice string, date pytime.Date, start, end int64) (*Day, error) {
	if err := f.load(); err != nil {
		return nil, err
	}
	var turbos []*Series
	of := map[int64]*Series{}
	for i := range f.rows {
		row := &f.rows[i]
		if row.indice != indice || row.bar.At < start || row.bar.At >= end {
			continue
		}
		one := of[row.turbo.ID]
		if one == nil {
			if !row.known {
				continue
			}
			one = &Series{Turbo: row.turbo}
			of[row.turbo.ID] = one
			turbos = append(turbos, one)
		}
		one.Bars = append(one.Bars, row.bar)
	}
	for _, one := range turbos {
		one.sorted()
	}
	var listened []int64
	for moment, heard := range f.listened {
		if moment < start || moment >= end {
			continue
		}
		if listened == nil {
			listened = []int64{} // the recorder has its say, were it that it heard nothing
		}
		if heard {
			listened = append(listened, moment)
		}
	}
	return NewDay(date, start, end, indice, turbos, listened), nil
}

// Close lets go of nothing: the files were closed as they were read.
func (f *Files) Close() {}

func (f *Files) load() error {
	if f.read {
		return nil
	}
	ids := map[string]int64{}
	err := eachFile(filepath.Join(f.root, "saxo", "*.csv.gz"), true, func(row map[string]string) error {
		id, err := strconv.ParseInt(row["instrument_id"], 10, 64)
		if row["instrument_id"] == "" {
			// Not linked to the admin's instruments: a number of its own, below theirs.
			key := row["uic"] + "\x00" + row["asset_type"]
			if ids[key] == 0 {
				ids[key] = -int64(len(ids) + 1)
			}
			id, err = ids[key], nil
		}
		if err != nil || row["role"] != "turbo" {
			return err
		}
		read, err := turboRow(row)
		read.turbo.ID = id
		f.rows = append(f.rows, read)
		return err
	})
	if err != nil {
		return err
	}
	err = eachFile(filepath.Join(f.root, "saxo", "coverage-*.csv"), false, func(row map[string]string) error {
		at, err := time.Parse(pytime.Zulu, row["ts"])
		if err != nil {
			return err
		}
		if f.listened == nil {
			f.listened = map[int64]bool{}
		}
		f.listened[at.Unix()] = slices.Contains([]string{"1", "true", "t", "yes"}, strings.ToLower(strings.TrimSpace(row["feed_ok"])))
		return nil
	})
	f.read = err == nil
	return err
}

func turboRow(row map[string]string) (fileRow, error) {
	text := func(name string) *string {
		if row[name] == "" {
			return nil
		}
		value := row[name]
		return &value
	}
	at, err := time.Parse(pytime.Zulu, row["ts"])
	number := func(name string, absent float64) float64 {
		if row[name] == "" {
			return absent
		}
		x, wrong := strconv.ParseFloat(row[name], 64)
		err = errors.Join(err, wrong)
		return x
	}
	read := fileRow{indice: row["indice"], turbo: Turbo{
		AssetType: row["asset_type"], Symbol: text("symbol"), Description: text("description"), Issuer: text("issuer"),
		Level: number("barrier", 0), Direction: turbo.Direction(strings.ToLower(row["direction"])), Currency: text("currency"),
	}}
	read.known = row["barrier"] != "" && read.turbo.Direction.Known()
	if row["uic"] != "" {
		uic, wrong := strconv.ParseInt(row["uic"], 10, 64)
		err = errors.Join(err, wrong)
		read.turbo.UIC = &uic
	}
	for _, name := range []string{"bid_open", "bid_high", "bid_low", "bid_close"} {
		if row[name] == "" {
			err = errors.Join(err, fmt.Errorf("a bar without its %s", name))
		}
	}
	read.bar = Bar{
		At: at.Unix(), Open: number("bid_open", 0), High: number("bid_high", 0), Low: number("bid_low", 0), Close: number("bid_close", 0),
		AskOpen: number("ask_open", math.NaN()), AskClose: number("ask_close", math.NaN()), DelayMinutes: int32(number("delayed_minutes", 0)),
	}
	return read, err
}

// eachFile reads the rows of the files a pattern names, in the order of their names, by the names of their columns.
func eachFile(pattern string, compressed bool, take func(row map[string]string) error) error {
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return err
	}
	slices.Sort(paths)
	for _, path := range paths {
		if err := eachRow(path, compressed, take); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

func eachRow(path string, compressed bool, take func(row map[string]string) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var content io.Reader = file
	if compressed {
		if content, err = gzip.NewReader(file); err != nil {
			return err
		}
	}
	reader := csv.NewReader(content)
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = true
	header, err := reader.Read()
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	names := slices.Clone(header)
	row := make(map[string]string, len(names))
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		clear(row)
		for i, name := range names[:min(len(names), len(fields))] {
			row[name] = fields[i]
		}
		if err := take(row); err != nil {
			return err
		}
	}
}
