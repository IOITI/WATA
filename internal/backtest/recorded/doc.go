// Package recorded holds the days a backtest trades on: the turbos the price recorder kept for an index, their
// ten-second bars, and when the recorder was listening. It reads them from the database or from files, a day at a time.
//
// A bar opens on the quote standing as its ten seconds began, so the price at a moment is read at the first boundary at
// or after it: up to ten seconds late, never early. A moment itself is never rounded, only where its price is read.
//
// A day belongs to one goroutine: what is worked out of its bars is kept with them as it is first asked for.
package recorded
