package capital

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pytime"
)

// The feed keeps two kinds of files, one for each instrument and day of UTC, which others read: the backtests that run on
// files, the console, the disk's collector. A day still being written has Unfinished after its name.
const (
	fileOfDay  = ".csv.gz"
	Unfinished = ".part"
)

// BarsFolder is where the ten-second bars of an instrument's finished days are, in the history of prices.
func BarsFolder(prices, label string) string { return filepath.Join(prices, "capital", "bars", label) }

// QuotesFolder is where every quote received of an instrument is.
func QuotesFolder(prices, label string) string {
	return filepath.Join(prices, "capital", "quotes", label)
}

// DayFile is the name of a day's file.
func DayFile(day pytime.Date) string { return day.String() + fileOfDay }

// DaysIn are the days that have a file in a folder, in order.
func DaysIn(folder string) []pytime.Date {
	files, _ := os.ReadDir(folder) // a folder that cannot be read has none
	var days []pytime.Date
	for _, file := range files {
		if name, is := strings.CutSuffix(file.Name(), fileOfDay); is {
			if day, err := pytime.ParseDate(name); err == nil {
				days = append(days, day)
			}
		}
	}
	slices.SortFunc(days, pytime.Date.Compare)
	return slices.Compact(days)
}
