package message

import "regexp"

// TurboName is what Saxo's name for a turbo says of it: "NASDAQ 100 TurboXL Long 29041.6342 Saxo".
type TurboName struct {
	Index     string // what it follows: NASDAQ 100
	Kind      string // Turbo, TurboXL
	Direction string // Long or Short, in Saxo's own letters
	Level     string // the level it is knocked out at, in Saxo's own digits
	Issuer    string
}

// turboName takes a letter or a digit of any alphabet in a word, as Python's \w does, and a line's end after the last
// one, as its $ does.
var turboName = regexp.MustCompile(`^(.*) ([\p{L}\p{N}_]+) ([\p{L}\p{N}_]+) ([0-9]+(?:\.[0-9]+)?) ([\p{L}\p{N}_]+)\n?$`)

// ReadTurboName reads the name of a turbo; false for that of anything else.
func ReadTurboName(description string) (TurboName, bool) {
	read := turboName.FindStringSubmatch(description)
	if read == nil {
		return TurboName{}, false
	}
	return TurboName{Index: read[1], Kind: read[2], Direction: read[3], Level: read[4], Issuer: read[5]}, true
}
