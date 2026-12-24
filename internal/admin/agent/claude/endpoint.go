//go:build !conformance

package claude

// endpoint is where the API is: written here, never read from the configuration or the environment, since an address
// read from elsewhere could send the key there.
func endpoint() string { return "https://api.anthropic.com/" }
