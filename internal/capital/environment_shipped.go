//go:build !conformance

package capital

// standingIn gives an address as it is. Only a program built for the tests, with the tag conformance, looks elsewhere for
// Capital.com: what is shipped has no way to be sent to another address, with its key.
func standingIn(address string) string { return address }
