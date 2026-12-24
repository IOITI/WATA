package prices

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	exportUsage = `usage: wataprices [-h] --from FIRST_DAY [--to LAST_DAY] [--indice INDICE]
                  [--out OUT]
`
	exportHelp = `
Export recorded ten-second bars to a csv.gz file.

options:
  -h, --help        show this help message and exit
  --from FIRST_DAY  first day, YYYY-MM-DD
  --to LAST_DAY     last day included (default: the first day)
  --indice INDICE   only the instruments of this indice, e.g. us100
  --out OUT         file to write (default:
                    var/lib/price_export/prices_<from>_<to>.csv.gz)
`
)

// period is what Export is asked for: days of the trading timezone, both included.
type period struct {
	first, last pytime.Date
	index, path string
	nameless    bool // the index asked for is "", which is that of no instrument
}

func (p *period) form() form {
	return form{
		program: "wataprices", usage: exportUsage, help: exportHelp, needed: "--from",
		options: []option{aDay("--from", &p.first), aDay("--to", &p.last), {name: "--indice", take: func(value string) error {
			p.index, p.nameless = value, value == ""
			return nil
		}}, aText("--out", &p.path)},
	}
}

func (p *period) check() error {
	p.last = cmp.Or(p.last, p.first)
	if p.last.Before(p.first) {
		return errors.New("--to is before --from")
	}
	return nil
}

// bounds go from the start of the first day to the end of the last.
func (p *period) bounds(zone *time.Location) (from, until time.Time) {
	return p.first.Localize(0, 0, 0, zone), p.last.Add(1).Localize(0, 0, 0, zone)
}

// Export writes the bars recorded over some days to a compressed file, for a backtest outside WATA: one line for each
// instrument and ten seconds, with its description, its direction and its knock-out level beside its prices.
//
//	--from 2026-10-12 --to 2026-10-16 --indice us100
func Export(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	var asked period
	if code, ends := asked.form().read(arguments, asked.check, out, wrong); ends {
		return code
	}
	return run(ctx, logging.OnTerminal(wrong, "%(message)s"), wrong, func(ctx context.Context, c *config.Config, log *logging.Log) error {
		zone := c.Text("trade.config.general.timezone", "Europe/Paris")
		in, err := pytime.Zone(zone)
		if err != nil {
			return err
		}
		from, until := asked.bounds(in)
		path := cmp.Or(asked.path, filepath.Join(folder, fmt.Sprintf("prices_%s_%s.csv.gz", asked.first, asked.last)))
		db, err := postgres.Open(postgres.Address(c), postgres.Options{Min: 1, Max: 1}, log.Logger)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Ping(ctx); err != nil {
			return err
		}
		count := 0
		err = compressed(path, func(to *bufio.Writer) error {
			if _, err := to.WriteString(columns); err != nil {
				return err
			}
			if asked.nameless {
				return nil
			}
			return db.EachRecordedBar(ctx, from, until, asked.index, func(one *postgres.RecordedBar) error {
				count++
				_, err := to.Write(appendBar(to.AvailableBuffer(), one))
				return err
			})
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%d bars from %s to %s (%s) written to %s\n", count, asked.first, asked.last, zone, path)
		return nil
	})
}

// columns are the first line of the file. The moment of a bar is its start, in UTC.
const columns = "ts,uic,asset_type,symbol,description,role,indice,direction,barrier,issuer," +
	"bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,updates,delayed_minutes\r\n"

// appendBar adds the line of a bar. What is not known is left empty.
func appendBar(line []byte, of *postgres.RecordedBar) []byte {
	i, bar := &of.Instrument, &of.Bar
	line = time.Unix(bar.Start, 0).UTC().AppendFormat(line, "2006-01-02T15:04:05Z,")
	line = strconv.AppendInt(line, i.UIC, 10)
	for _, text := range [...]string{i.AssetType, known(i.Symbol), known(i.Description), i.Role, i.Index, i.Direction} {
		line = append(append(line, ','), cell(text)...)
	}
	line = append(line, ',')
	if i.Barrier != nil {
		line = pynum.AppendRepr(line, *i.Barrier)
	}
	line = append(append(line, ','), cell(known(i.Issuer))...)
	for _, price := range [...]float64{
		bar.Bid.Open, bar.Bid.High, bar.Bid.Low, bar.Bid.Close, bar.Ask.Open, bar.Ask.High, bar.Ask.Low, bar.Ask.Close,
	} {
		line = append(line, ',')
		if !bars.IsMissing(price) {
			line = pynum.AppendRepr(line, price)
		}
	}
	line = strconv.AppendInt(append(line, ','), int64(bar.Updates), 10)
	line = strconv.AppendInt(append(line, ','), int64(bar.DelayedMinutes), 10)
	return append(line, "\r\n"...)
}

func known(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// cell is a text as Python's csv writes it: between quotes when it would be read otherwise without them.
func cell(text string) string {
	if !strings.ContainsAny(text, ",\"\r\n") {
		return text
	}
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
}
