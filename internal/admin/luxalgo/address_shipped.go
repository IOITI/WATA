//go:build !conformance

package luxalgo

// standingIn gives an address as it is. Only a program built for the tests, with the tag conformance, looks elsewhere for
// LuxAlgo: what is shipped has no way to be sent to another address, with the account's token.
func standingIn(address string) string { return address }
