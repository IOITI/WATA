//go:build !conformance

package restarts

// here is the control service, on the network that the console alone shares with it, and the file of the token both are given.
func here() (address, token string) {
	return "http://service_control1:8090", "/run/secrets/service_control_token"
}
