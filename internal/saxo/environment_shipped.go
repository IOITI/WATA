//go:build !conformance

package saxo

// standingIn gives an environment as it is. Only a program built for the tests, with the tag conformance, looks elsewhere
// for Saxo: what is shipped has no way to be sent to another address.
func standingIn(e Environment) Environment { return e }
