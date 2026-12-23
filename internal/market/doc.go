// Package market knows when the market is open and what is about to move it: the trading hours, the days the US market
// is closed or closes early, and the US releases around which WATA keeps out.
//
// Its two calendars are files, each row naming the official page it was read from, and must be kept ahead. They are the
// ones of src/trade/data, copied here so that a program holds them: a test holds the two pairs equal.
//
// A moment is in seconds since 1970, as the recorded bars and the signals have it.
package market
