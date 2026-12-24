package prices

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// report is what Tradable writes.
func (a *answers) report() string {
	lines := []string{fmt.Sprintf("Saxo session: TradeLevel %s, DataLevel %s", cmp.Or(a.session.TradeLevel, "None"), cmp.Or(a.session.DataLevel, "None"))}
	if t := a.trips; t != nil {
		then := cmp.Or(t.then, &spread{})
		lines = append(lines, fmt.Sprintf(
			"Gateway round trip (%d requests, %s): %s s for the first (it opens the connection), then %s s at the median, %s s at p90",
			roundTrips, strings.Join(t.versions, ", "), shortly(t.first), shortly(then.median), shortly(then.p90),
		))
	}
	for _, one := range a.turbos {
		lines = append(append(lines, ""), one.lines()...)
		if f := a.figures[one.uic]; f != nil {
			lines = append(lines, f.lines()...)
		}
	}
	if len(a.notes) > 0 {
		lines = append(lines, "", "Notes:")
		for _, note := range a.notes {
			lines = append(lines, "    "+note)
		}
	}
	if a.writtenTo != "" {
		lines = append(lines, "", "Every message: "+a.writtenTo)
	}
	return strings.Join(lines, "\n")
}

// lines say what Saxo takes as orders on a turbo.
func (t *turbo) lines() []string {
	description := t.details.Get("Description")
	if !pyjson.Truthy(description) {
		description = t.description
	}
	title := fmt.Sprintf("UIC %d  %s  %s", t.uic, t.assetType, orNothing(description))
	if t.index != "" {
		title += fmt.Sprintf("  (%s %s)", t.index, t.direction)
	}
	exchange := t.details.Get("ExchangeId")
	if !pyjson.Truthy(exchange) {
		exchange = t.details.Get("Exchange")
		if named, is := exchange.(*pyjson.Object); is {
			exchange = named.Get("ExchangeId")
		}
	}
	traded := fmt.Sprintf("    tradable: %s; exchange %s", pytext.Str(t.details.Get("IsTradable")), pytext.Str(exchange))
	if issuer := t.details.Get("IssuerName"); pyjson.Truthy(issuer) {
		traded += "; issuer " + pytext.Str(issuer)
	}
	lines := []string{title, traded}
	types := orderTypes(t.details)
	if len(types) > 0 {
		each := make([]string, len(types))
		for i, one := range types {
			each[i] = one.name
			if len(one.durations) > 0 {
				each[i] += " (" + strings.Join(one.durations, ", ") + ")"
			}
		}
		lines = append(lines, "    orders Saxo takes: "+strings.Join(each, "; "))
	}
	for _, order := range orders(types) {
		lines = append(lines, "    "+order)
	}
	return lines
}

// lines compare the two prices of a turbo.
func (f *figures) lines() []string {
	lines := []string{"    InfoPrice: " + f.info.said(), "    tradable price: " + f.tradable.said()}
	if a := f.apart; a != nil {
		lines = append(lines, fmt.Sprintf(
			"    apart: the InfoPrice's ask stood %s %% from the tradable ask at the median, %s %% at p90, %s %% at most (signed median %s %%)",
			shortly(a.percent.median), shortly(a.percent.p90), shortly(a.percent.most), shortly(a.signed),
		))
	}
	if l := f.lead; l != nil {
		lines = append(lines, fmt.Sprintf(
			"    lead: the InfoPrice is closest to the tradable price %d s later (%s %% apart then, %s %% at the same moment)",
			l.seconds, shortly(l.then), shortly(l.atOnce),
		))
	}
	return lines
}

func (h *heard) said() string {
	counted := fmt.Sprintf("%d messages, %d changes", h.messages, h.changes)
	if h.changes == 1 {
		counted = fmt.Sprintf("%d messages, 1 change", h.messages)
	}
	if b := h.between; b != nil {
		counted += fmt.Sprintf(", every %s s at the median, %s s at p90, %s s at most", shortly(b.median), shortly(b.p90), shortly(b.most))
	}
	counted += "; " + cmp.Or(strings.Join(h.priceTypes, ", "), "no quote")
	if late, _ := h.delayed.(int); late != 0 {
		counted += fmt.Sprintf("; delayed %d min", late)
	}
	return counted
}

// shortly is a number with six digits at most.
func shortly(x float64) string { return pynum.General(x, 6) }
