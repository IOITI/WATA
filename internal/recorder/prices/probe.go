package prices

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/recorder"
)

const (
	probeUsage = `usage: python -m src.price_recorder.probe [-h]
                                          (--uic UIC | --keywords KEYWORDS)
                                          [--asset-types ASSET_TYPES]
                                          [--label LABEL]
`
	probeHelp = `
Check whether Saxo prices an instrument for this account.

options:
  -h, --help            show this help message and exit
  --uic UIC             a Saxo instrument number, e.g. the underlying of an
                        indice
  --keywords KEYWORDS   a search, e.g. "US Tech 100"
  --asset-types ASSET_TYPES
                        for a search (default: StockIndex,CfdOnIndex)
  --label LABEL         the indice name to put in the suggested configuration
                        entry
`
)

// mostListed is how many instruments a search gives.
const mostListed = 20

// turboTypes are Saxo's names for what WATA calls a turbo: never what stands for an index.
var turboTypes = []string{"WarrantKnockOut", "WarrantOpenEndKnockOut", "MiniFuture", "WarrantDoubleKnockOut"}

// sought is what Probe is asked about: an instrument by its number, or those a search finds.
type sought struct {
	uic                  *int
	keywords, assetTypes string
	label                string // the index the instrument would be recorded for
}

func (s *sought) form() form {
	return form{
		program: "python -m src.price_recorder.probe", usage: probeUsage, help: probeHelp, oneOf: []string{"--uic", "--keywords"},
		options: []option{
			aWhole("--uic", func(uic int) { s.uic = &uic }), aText("--keywords", &s.keywords), aText("--asset-types", &s.assetTypes),
			aText("--label", &s.label),
		},
	}
}

// Probe says whether Saxo gives this account a price for an instrument, before the recorder is told to record it
// (trade.config.price_recorder.instruments):
//
//	--uic 1909050
//	--keywords "US Tech 100"
//
// The underlying of the turbos is an index, and an index is not always quoted to an account: this shows which instrument is,
// and how late its price comes. It also says whether Saxo counts a volume for it, which is what record_volume would record: to
// be asked of a turbo before that is switched on.
func Probe(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	asked := sought{assetTypes: "StockIndex,CfdOnIndex", label: "us100"}
	if code, ends := asked.form().read(arguments, nil, out, wrong); ends {
		return code
	}
	// Python writes the warnings of a command that opens no log as they are, and those of its Saxo library not at all.
	return run(ctx, logging.OnTerminal(wrong, "%(message)s", "src.saxo_openapi"), wrong, func(ctx context.Context, c *config.Config, log *logging.Log) error {
		db, err := postgres.Occasional(c, log.Logger)
		if err != nil {
			return err
		}
		defer db.Close()
		// As Python's, it does not read the application that WATA logs in as where it is sealed: a login that lapses now is not
		// renewed by this command.
		client, err := enter(ctx, program.Credentials(role, db, c, log), nil, db, log)
		if err != nil {
			return err
		}
		defer client.Close()
		answers, err := asked.answers(ctx, client, client.Account.Key)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, log.Secrets.Redact(said(answers, asked.label)))
		return nil
	})
}

// quoted is what Probe asks of Saxo.
type quoted interface {
	Instruments(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error)
	InstrumentsDetails(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error)
	InfoPrices(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error)
}

// answers ask Saxo for the price of each instrument sought, one after the other.
func (s *sought) answers(ctx context.Context, saxo quoted, account string) ([]answer, error) {
	rows, number, err := []*pyjson.Object(nil), "Uic", error(nil)
	if s.uic != nil {
		rows, err = saxo.InstrumentsDetails(ctx, pyjson.Obj("Uics", strconv.Itoa(*s.uic), "AccountKey", account))
	} else {
		number = "Identifier"
		rows, err = saxo.Instruments(ctx, pyjson.Obj("Keywords", s.keywords, "AssetTypes", s.assetTypes, "$top", mostListed, "AccountKey", account))
	}
	if err != nil {
		return nil, err
	}
	var all []answer
	for _, row := range rows {
		if row.Get(number) == nil || !pyjson.Truthy(row.Get("AssetType")) {
			continue
		}
		one := answer{uic: row.Get(number), assetType: pytext.Str(row.Get("AssetType")), symbol: row.Get("Symbol"), description: row.Get("Description")}
		one.ask(ctx, saxo, account)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		all = append(all, one)
	}
	return all, nil
}

// answer is what Saxo says of the price of an instrument, and whether the recorder could record it.
type answer struct {
	uic                 any
	assetType           string
	symbol, description any

	row        *pyjson.Object // of prices, nil when none came
	volume     string         // whether Saxo counts one, in words
	recordable bool
	why        string
}

func (a *answer) ask(ctx context.Context, saxo quoted, account string) {
	prices := func(fields string) ([]*pyjson.Object, error) {
		return saxo.InfoPrices(ctx, pyjson.Obj("AccountKey", account, "Uics", pytext.Str(a.uic), "AssetType", a.assetType, "FieldGroups", fields))
	}
	rows, refused := prices("Quote," + recorder.VolumeFields)
	if refused != nil {
		// It may be the volume that Saxo refuses: the quote is what the recorder cannot do without.
		var err error
		if rows, err = prices("Quote"); err != nil {
			a.why = "request refused: " + err.Error()
			return
		}
	}
	if len(rows) == 0 {
		a.why = "Saxo returned no price row"
		return
	}
	a.row = rows[0]
	volume, counted := recorder.VolumeIn(a.row)
	switch {
	case refused != nil:
		a.volume = fmt.Sprintf("Saxo refuses a request that asks for it (%s): leave record_volume off", refused)
	case counted:
		a.volume = pynum.General(volume, 6) + " today: record_volume would record it"
	default:
		a.volume = "Saxo gives none for it: record_volume would record nothing"
	}
	quote, priced := bars.ReadQuote(a.row)
	a.recordable = priced
	switch {
	case !priced && a.row.In("Quote").Get("MarketState") == "Closed":
		a.why = "the market is closed right now: try again in trading hours"
	case !priced:
		a.why = "no price for this account (no market or no access to its data)"
	case quote.DelayedMinutes != 0:
		a.why = fmt.Sprintf("recordable, but the price is %d min late", quote.DelayedMinutes)
	default:
		a.why = "recordable, in real time"
	}
}

// late says that Saxo gives the price some minutes after the market's.
func (a *answer) late() bool { return pyjson.Truthy(a.row.In("Quote").Get("DelayedByMinutes")) }

// said is what the command writes, with the entry to put in the configuration for the instrument that would do best.
func said(answers []answer, label string) string {
	if len(answers) == 0 {
		return "Saxo lists no such instrument."
	}
	var lines []string
	for _, a := range answers {
		lines = append(lines, fmt.Sprintf("UIC %s  %s  %s  %s", pytext.Str(a.uic), a.assetType, orNothing(a.symbol), orNothing(a.description)))
		if a.row != nil {
			quote := func(name string) string { return pytext.Str(a.row.In("Quote").Get(name)) }
			lines = append(lines, fmt.Sprintf("    bid %s  ask %s  mid %s  (%s/%s, market %s)",
				quote("Bid"), quote("Ask"), quote("Mid"), quote("PriceTypeBid"), quote("PriceTypeAsk"), quote("MarketState")),
				"    volume: "+a.volume)
		}
		lines = append(lines, "    -> "+a.why)
	}
	// A turbo is recorded because the trader could buy it, never as the index of the turbos.
	stands := func(a answer) bool { return a.recordable && !slices.Contains(turboTypes, a.assetType) }
	best := slices.IndexFunc(answers, func(a answer) bool { return stands(a) && !a.late() })
	if best < 0 {
		best = slices.IndexFunc(answers, stands)
	}
	if best >= 0 {
		entry := pyjson.Obj("label", label, "uic", answers[best].uic, "asset_type", answers[best].assetType)
		lines = append(lines, "", "To record it, in trade.config.price_recorder.instruments:", "    "+string(pyjson.MustMarshal(entry, pyjson.Style{})))
	}
	return strings.Join(lines, "\n")
}

// orNothing is a text as it is shown, nothing for what Saxo does not say.
func orNothing(text any) string {
	if !pyjson.Truthy(text) {
		return ""
	}
	return pytext.Str(text)
}
