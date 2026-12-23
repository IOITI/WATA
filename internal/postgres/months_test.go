package postgres

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func TestAMonthHasThePartitionPythonGivesIt(t *testing.T) {
	type question struct {
		Day   string `json:"day"`
		Later int    `json:"later"`
		Name  string `json:"name"`
		First string `json:"first"`
		Next  string `json:"next"`
	}
	reference.Each(t, "months", func(c question) error {
		day, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		name, first, next := saxoPrices.month(day, c.Later)
		if got := (question{c.Day, c.Later, name, first.String(), next.String()}); got != c {
			return reference.Different(fmt.Sprintf("%d months after %s", c.Later, c.Day), got, c)
		}
		return nil
	})
}
