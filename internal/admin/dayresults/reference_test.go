package dayresults_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/dayrisk"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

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

func list(text string) []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, one := range read(text).([]any) {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

func same(asked, got, want string) error {
	if got != want {
		return reference.Different(asked, got, want)
	}
	return nil
}

func number(value any) float64 {
	x, _ := pyjson.Number(value)
	return x
}

func TestSessions(t *testing.T) {
	reference.Each(t, "sessions", func(c struct{ Days, Trades, Sessions, After, Settings, Answer string }) error {
		var sessions []dayresults.Session
		for _, one := range read(c.Sessions).([]any) {
			of := one.([]any)
			session := dayresults.Session{Day: of[0].(string), RunDay: of[1].(string)}
			for _, window := range of[2].([]any) {
				span := window.([]any)
				session.Windows = append(session.Windows, dayresults.Span{Name: span[0].(string), Start: number(span[1]), End: number(span[2])})
			}
			sessions = append(sessions, session)
		}
		var after []int
		for _, minutes := range read(c.After).([]any) {
			after = append(after, int(number(minutes)))
		}
		settings, _ := read(c.Settings).(*pyjson.Object)
		got := dayresults.Results(list(c.Days), list(c.Trades), sessions, after, dayrisk.Cap(settings))
		return same(c.Trades, said(got), c.Answer)
	})
}

func TestRankings(t *testing.T) {
	reference.Each(t, "rankings", func(c struct{ Entries, Ranking, Best string }) error {
		if err := same(c.Entries, said(dayresults.Ranking(list(c.Entries))), c.Ranking); err != nil {
			return err
		}
		var best any
		if found := dayresults.BestOf(list(c.Entries)); found != nil {
			best = found
		}
		return same(c.Entries, said(best), c.Best)
	})
}

func TestMatrices(t *testing.T) {
	reference.Each(t, "matrices", func(c struct {
		Rows, Labels, Columns, Seed, Answer string
		Minimum                             int
	}) error {
		var rows []dayresults.Row
		for _, o := range list(c.Rows) {
			row := dayresults.Row{Configuration: o.Get("configuration"), Name: o.Get("name")}
			for day, value := range o.In("results").All() {
				row.Results = append(row.Results, dayresults.DayValue{Day: day, Value: number(value)})
			}
			rows = append(rows, row)
		}
		labels := map[string]string{}
		for day, label := range read(c.Labels).(*pyjson.Object).All() {
			if text, is := label.(string); is {
				labels[day] = text
			}
		}
		var columns []string
		for _, column := range read(c.Columns).([]any) {
			columns = append(columns, column.(string))
		}
		return same(c.Rows, said(dayresults.Matrix(rows, labels, columns, c.Minimum, c.Seed)), c.Answer)
	})
}

func TestTables(t *testing.T) {
	reference.Each(t, "tables", func(c struct {
		Rows, Days, Answer string
		Minimum            int
	}) error {
		var rows []dayresults.KindRow
		for _, o := range list(c.Rows) {
			row := dayresults.KindRow{About: o}
			for day, result := range o.In("results").All() {
				row.Results = append(row.Results, dayresults.DayResult{Day: day, Result: result.(*pyjson.Object)})
			}
			rows = append(rows, row)
		}
		var days []string
		for _, day := range read(c.Days).([]any) {
			days = append(days, day.(string))
		}
		return same(c.Rows, said(dayresults.KindTable(rows, days, c.Minimum)), c.Answer)
	})
}
