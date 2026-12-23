package verdict

import (
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rules"
)

// A choice's figures are a sweep's, and those of a run made from one of its combinations.
var choiceFigures = []string{"held_out_percent", "walk_forward_percent", "pbo", "deflated_sharpe"}

// CriteriaFigures are the figures an experiment's criteria may bound.
func CriteriaFigures() []string {
	return append([]string{"total_percent", "trades", "days", "win_rate", "profit_factor", "worst_drawdown", "sharpe",
		"beaten", "edge_t"}, append(slices.Clone(choiceFigures), "family_deflated")...)
}

// choiceFigure is what is known of the choice a run comes from: a sweep's own, or for a run made from one of its
// combinations, that sweep's (chosen_in, with the combination's place in it, cell). Nothing for any other run, and for
// a stress, of either kind, which chooses nothing.
func choiceFigure(figure string, run *pyjson.Object) (float64, bool) {
	chosenIn, _ := run.Get("chosen_in").(*pyjson.Object)
	sweep := run
	if chosenIn != nil && chosenIn.Len() > 0 {
		sweep = chosenIn
	} else {
		chosenIn = nil
	}
	if pyjson.Truthy(sweep.Get("stress_of")) || pyjson.Truthy(sweep.Get("noise_of")) {
		return 0, false
	}
	headline := object(sweep.Get("headline"))
	grid := object(headline.Get("grid"))
	best, chosen := ChosenCell(grid)
	switch {
	case figure == "held_out_percent" && chosenIn != nil:
		// On the days held out from the choice, the run's own results.
		first, _ := grid.Get("held_out_from").(string)
		var held []float64
		for _, day := range DayPercents(object(run.Get("summary"))) {
			if first != "" && day.Day >= first {
				held = append(held, day.Percent)
			}
		}
		if len(held) == 0 {
			return 0, false
		}
		return rules.Compounded(held), true
	case figure == "held_out_percent":
		if !chosen {
			return 0, false
		}
		return number(object(object(list(grid.Get("cells"))[best]).Get("held_out")).Get("total_percent"))
	case figure == "walk_forward_percent":
		return number(object(object(sweep.Get("summary")).Get("walk_forward")).Get("total_percent"))
	case figure == "deflated_sharpe" && chosenIn != nil:
		// Measured on the sweep's best combination alone, so unknown for a run made from another.
		var want any
		if chosen {
			want = int64(best)
		}
		if !pyjson.Equal(chosenIn.Get("cell"), want) {
			return 0, false
		}
	}
	return number(object(headline.Get(figure)).Get("probability"))
}

// FigureOf is a figure an experiment's criteria may bound, read from a finished run as its page describes it (its
// headline and whole summary), with its research and, for a run made from a sweep's combination, that sweep
// (chosen_in).
func FigureOf(figure string, run *pyjson.Object) (value float64, known bool) {
	if slices.Contains(choiceFigures, figure) {
		return choiceFigure(figure, run)
	}
	headline := object(run.Get("headline"))
	figures := object(object(run.Get("summary")).Get("figures"))
	switch figure {
	case "total_percent", "trades", "win_rate", "worst_drawdown":
		if found := headline.Get(figure); found != nil {
			return number(found)
		}
		return number(figures.Get(figure))
	case "days":
		return number(headline.Get("days"))
	case "profit_factor":
		return number(figures.Get("profit_factor"))
	case "sharpe":
		// Brought to a year, so given from 20 days only.
		return number(object(figures.Get("risk")).Get("sharpe"))
	case "beaten":
		return number(headline.Get("beaten"))
	case "edge_t":
		if edge, is := headline.Get("edge").(*pyjson.Object); is {
			return number(HeadlineEdge(edge).T)
		}
	case "family_deflated":
		return number(object(object(run.Get("research")).Get("family")).Get("probability"))
	}
	return 0, false
}

// CriteriaMet gives each criterion an experiment set itself with the run's figure (figure_value) and whether it was met
// (met, null without a figure).
func CriteriaMet(criteria []any, run *pyjson.Object) []any {
	found := []any{}
	names := CriteriaFigures()
	for _, entry := range criteria {
		criterion := object(entry).Clone()
		figure, _ := criterion.Get("figure").(string)
		var value float64
		known := false
		if slices.Contains(names, figure) {
			value, known = FigureOf(figure, run)
		}
		var met any
		if known {
			if criterion.Get("bound") == "at_least" {
				met = value >= real(criterion.Get("value"))
			} else {
				met = value <= real(criterion.Get("value"))
			}
		}
		found = append(found, criterion.Set("figure_value", optional(value, known)).Set("met", met))
	}
	return found
}
