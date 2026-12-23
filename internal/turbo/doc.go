// Package turbo knows Saxo's knock-out warrants: which of them is bought for a signal, how far its quote can be
// believed, and what it is worth between two quotes.
//
// A turbo follows its index at about a cent a point, and is worth nothing once the index reaches its knock-out level.
// Saxo sends a new quote of one about every 30 seconds, and fills an order at its live price.
//
// Everything here is pure, for the trader, the position monitor, the watchlist manager and the backtests alike.
package turbo
