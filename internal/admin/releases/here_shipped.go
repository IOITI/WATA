//go:build !conformance

package releases

// shared is the folder of WATA that the server and its containers have in common.
func shared() string { return "/app/var/lib" }
