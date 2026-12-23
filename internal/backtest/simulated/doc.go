// Package simulated trades recorded days as WATA would have: the signals reach the trader one after the other, it checks
// them, sells and buys, and the position monitor watches what was bought, ten seconds at a time.
//
// The order of things is the live one:
//
//   - an entry refused buys nothing; with the setting for it, it still sells the positions held the other way, when the
//     signal itself stands;
//   - an entry taken closes every position first and buys with what they gave, or, with a cash reserve, buys first and
//     closes the others after;
//   - "close-position" closes everything, "close-long" and "close-short" one side; the end of the day is the scheduler's
//     "close-position";
//   - the monitor sells on the stop-loss, the take-profit, the trailing stop and the day's target, on the turbo's bid.
//
// Inside ten seconds the bid is taken to go from its open to its low and its high, the nearer to its close last, and the
// monitor looks at each of the four. A turbo's new quote is taken to come in the middle of its ten seconds.
//
// Saxo quotes a turbo about every 30 seconds and fills an order at its live price: an order may be priced at the turbo's
// next quote, a position judged only once its bid has changed since its purchase, and judged on the index between two
// quotes, as the position monitor does (package turbo).
//
// A sale Saxo cannot take, the turbo not being quoted when the order leaves, is left to the position monitor, as live
// hands it over: tried again with its growing waits, and filled once Saxo quotes the turbo again, its money only then. A
// turbo not quoted again that day is sold on the next recorded day it is; never, and the run ends with the trade said
// unresolved, at its last bid. A turbo whose quotes stop as the index reaches its knock-out level is knocked out there, at
// nothing: what Saxo pays back of it is not known.
package simulated
