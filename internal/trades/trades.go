// Package trades says how closed trades ended, on the real account as in a backtest: by what sold them, by their hour,
// by how long they were held, and how much of their best was kept.
package trades

import "strings"

// exitGroups name what sold a trade by a mark in its reason, which the position monitor and the trader write in words:
// "Performance (Stoploss (-15%) hit at -16.2%)", "Explicit Close (All)". The first one found wins: the close of one
// position comes before the others.
var exitGroups = []struct{ group, mark string }{
	{"Stop-loss", "Stoploss"},
	{"Take-profit", "Takeprofit"},
	{"Trailing stop", "Trailing Stop"},
	{"Daily profit target", "Daily profit target"},
	{"Before a US release", "Flat before"},
	// Of a backtest that sells in two parts (internal/rules/twoparts).
	{"First target", "First target"},
	{"Stop of the rest", "Stop of the rest"},
	{"Operator (one position)", "Explicit Close (position"},
	{"Signal or end of day", "Explicit Close"},
	{"Closed at Saxo", "SaxoAPI"},
}

// ExitGroup is what sold a trade, read from its close reason.
func ExitGroup(reason string) string {
	if reason == "" {
		return "Not recorded"
	}
	for _, one := range exitGroups {
		if strings.Contains(reason, one.mark) {
			return one.group
		}
	}
	return "Other"
}
