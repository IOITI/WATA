// Package saxo is Saxo Bank as WATA's services talk to it: what is asked of its OpenAPI, the orders among it, and how its
// answers and its refusals are read. The login is package login's, under it, and the live prices and positions package
// stream's.
//
// Real money goes through here. So a request leaves as WATA's Python sent it, one order a second at most, and never twice
// unless Saxo itself said it did not take it; and what became of it is said in the words the journal, the logs and the
// messages have always used.
package saxo
