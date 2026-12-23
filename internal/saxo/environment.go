package saxo

import (
	"errors"

	"github.com/IOITI/wata/internal/config"
)

// Environment is one of Saxo's two: that of the real accounts, or that of made-up money.
//
// Its addresses are written here and never read from the database: every container connects to PostgreSQL as the same
// user, so an address taken from a row could send the next code of a login, or the app's secret, elsewhere.
type Environment struct {
	Name      string
	API       string // what stands before the path of a request
	Stream    string // the same, for the streaming connections
	Authorize string // where the operator logs in and is given a code
	Token     string // where a code or a refresh token is turned into tokens
}

// The two of them, by the names saxo_auth.env gives them.
const (
	Live       = "live"
	Simulation = "simulation"
)

var environments = map[string]Environment{
	Live: {
		Name:      Live,
		API:       "https://gateway.saxobank.com/",
		Stream:    "https://live-streaming.saxobank.com/",
		Authorize: "https://live.logonvalidation.net/authorize",
		Token:     "https://live.logonvalidation.net/token",
	},
	Simulation: {
		Name:      Simulation,
		API:       "https://gateway.saxobank.com/sim/",
		Stream:    "https://sim-streaming.saxobank.com/sim/",
		Authorize: "https://sim.logonvalidation.net/authorize",
		Token:     "https://sim.logonvalidation.net/token",
	},
}

// EnvironmentOf is the one the configuration names (saxo_auth.env), the live one when it names none.
func EnvironmentOf(c *config.Config) (Environment, error) {
	name := Live
	if section := c.Section("saxo_auth"); section.Has("env") {
		name, _ = section.Get("env").(string) // null is not taken for the real accounts
	}
	environment, known := environments[name]
	if !known {
		return Environment{}, errors.New("saxo_auth.env must be one of live, simulation")
	}
	return standingIn(environment), nil
}
