//go:build conformance

package claude

import "os"

// endpoint, in a build the conformance runs, is the made-up API it names, and without one an address nothing answers
// at: such a build never asks the real one.
func endpoint() string {
	if named := os.Getenv("WATA_ANTHROPIC_API"); named != "" {
		return named + "/"
	}
	return "http://127.0.0.1:9/"
}
