package front

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/program"
)

// shownDifferences are the places a report names, the latest first.
const shownDifferences = 20

// Report prints what the front compared, read by read, in a screen (wata-admin --compared).
func Report(out io.Writer) error {
	c, err := program.Config()
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("WATA_CONFIG_PATH not set")
	}
	settings, err := admin.SettingsFrom(c)
	if err != nil {
		return err
	}
	openFindings(folderOf(settings), time.Now, nil).print(out)
	return nil
}

func (f *findings) print(out io.Writer) {
	if len(f.reads) == 0 {
		fmt.Fprintln(out, "Nothing was compared yet.")
		return
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "READ\tASKED\tSAME\tDIFFERENT\tLET GO\tPYTHON ms (median, p90)\tGO ms (median, p90)")
	for _, name := range sorted(f.reads) {
		of := f.reads[name]
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%s\t%s\n", name, of.asked, of.same, of.different, of.dropped, taken(of.python), taken(of.golang))
	}
	_ = table.Flush()
	if len(f.parted) == 0 {
		fmt.Fprintln(out, "\nNothing differs.")
		return
	}
	latest := slices.Clone(f.parted)
	slices.SortStableFunc(latest, func(a, b *difference) int {
		switch {
		case a.last > b.last:
			return -1
		case a.last < b.last:
			return 1
		}
		return 0
	})
	fmt.Fprintf(out, "\nWhere they part (%d, the latest first):\n", len(latest))
	for _, one := range latest[:min(len(latest), shownDifferences)] {
		where := one.where
		if where == "" {
			where = "the whole answer"
		}
		fmt.Fprintf(out, "  %s  %s at %s: %s, %d times, last on %s\n", one.last[:min(len(one.last), 19)], one.read, where, one.how, one.times, one.path)
	}
}

// taken says the median and the slowest tenth of the times.
func taken(times []float64) string {
	if len(times) == 0 {
		return "-"
	}
	held := slices.Sorted(slices.Values(times))
	return fmt.Sprintf("%.0f, %.0f", held[(len(held)-1)/2], held[(len(held)-1)*9/10])
}
