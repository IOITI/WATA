// Package rules holds WATA's trading rules, as they are decided: what refuses an entry, how large an order is, when a
// position is sold. One copy, for the trader, the position monitor and the backtests, which repeat them on recorded
// prices: a rule changed here is changed for the three.
//
// Everything here is pure: no clock, no database, no network. What is to be known is given.
package rules
