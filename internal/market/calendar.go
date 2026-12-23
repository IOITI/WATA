package market

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pytime"
)

var newYork = pytime.MustZone("America/New_York")

// warnDays is from how many days before a calendar's end its upkeep is said.
const warnDays = 30

// table is a calendar's file read: its rows by column name, the lines starting with # left out.
func table(content string) ([]map[string]string, error) {
	reader := csv.NewReader(strings.NewReader(content))
	reader.Comment = '#'
	lines, err := reader.ReadAll()
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	rows := make([]map[string]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		row := make(map[string]string, len(line))
		for i, name := range lines[0] {
			row[name] = line[i]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// digest names a calendar's content: a backtest notes it.
func digest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])[:16]
}

// inNewYork is the moment New York's clocks say clock ("08:30") on a day, whatever the clocks of either side.
func inNewYork(day pytime.Date, clock string) (float64, error) {
	hour, minute, err := clockTime(clock)
	if err != nil {
		return 0, err
	}
	return float64(day.Localize(hour, minute, 0, newYork).Unix()), nil
}

// clockTime reads "21:55".
func clockTime(text string) (hour, minute int, err error) {
	h, m, found := strings.Cut(text, ":")
	if found {
		if hour, err = strconv.Atoi(h); err == nil {
			minute, err = strconv.Atoi(m)
		}
	}
	if !found || err != nil {
		return 0, 0, fmt.Errorf("%q is not an hour and a minute", text)
	}
	return hour, minute, nil
}
