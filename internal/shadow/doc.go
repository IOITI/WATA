// Package shadow is what a Go service needs to run beside its live Python one without touching anything: a Saxo that
// takes no order, a database user that writes in schemas of its own alone, a configuration whose folders are its own, a
// note of what would have been said, and the report of where the two differ.
//
// It runs on the server that trades a live account: what it cannot do comes before what it does, and when in doubt it
// refuses to start and says why.
package shadow
