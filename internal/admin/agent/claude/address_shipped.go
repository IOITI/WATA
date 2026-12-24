//go:build !conformance

package claude

// endpoint is where the API is: written here, never read from the configuration or the environment, since an address
// read from elsewhere could send the key there. Only a program built for the tests, with the tag conformance, looks
// elsewhere: what is shipped has no way to be led to another address.
func endpoint() string { return "https://api.anthropic.com/" }
