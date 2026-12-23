// Package book reads what WATA traded, as its services wrote it down: its positions, the orders it sent to Saxo and what
// became of each, the signals and what the trader made of them, the account's value day after day. The pages, the operator's
// tools and the AI agent all read it here. Nothing is written.
package book

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	mostRows = 2000 // of a list
	// mostReplayed is how many rows a backtest of real signals, or a measure of the orders, reads at once: years of trading.
	mostReplayed = 20000
	// mostRequests is how many requests about one position are shown: a sale Saxo goes on refusing is tried again each second.
	mostRequests = 500
)

// Book is the database's part that says it.
type Book struct {
	DB   *postgres.DB
	Zone *time.Location // the trading timezone, whose days are counted
}

// Days are some days in a row, both ends included. An end that is nil is open.
type Days struct{ From, To *pytime.Date }

// clauses gathers the conditions of a query, and what it is given.
type clauses struct {
	all   []string
	given []any
}

// give adds an argument, and says how the query names it.
func (c *clauses) give(value any) string {
	c.given = append(c.given, value)
	return "$" + strconv.Itoa(len(c.given))
}

func (c *clauses) add(format string, values ...any) {
	c.all = append(c.all, fmt.Sprintf(format, values...))
}

// within keeps what happened on these days, by a column that holds a moment.
func (c *clauses) within(column string, days Days, zone *time.Location) {
	if days.From == nil && days.To == nil {
		return
	}
	day := fmt.Sprintf("(%s AT TIME ZONE %s)::date", column, c.give(zone.String()))
	if days.From != nil {
		c.add("%s >= %s::date", day, c.give(days.From.String()))
	}
	if days.To != nil {
		c.add("%s <= %s::date", day, c.give(days.To.String()))
	}
}

func (c *clauses) where() string {
	if len(c.all) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(c.all, " AND ")
}

// columns lists some of a table's, each under a prefix.
func columns(prefix, names string) string {
	return prefix + strings.ReplaceAll(names, ", ", ", "+prefix)
}
