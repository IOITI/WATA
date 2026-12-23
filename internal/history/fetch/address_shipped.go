//go:build !conformance

package fetch

// address is where Dukascopy keeps its hours, over HTTPS only.
func address() string { return "https://datafeed.dukascopy.com/datafeed" }

func scheme() string { return "https" }
