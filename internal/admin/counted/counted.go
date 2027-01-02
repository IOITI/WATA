// Package counted writes how many there are of a thing as the console's texts do: 1 trade, 3 trades.
package counted

import "strconv"

// Of is a count with its noun. A noun that takes more than an s gives its plural: Of(2, "process", "processes").
func Of[N int | int64](count N, one string, many ...string) string {
	noun := one
	if count != 1 {
		noun += "s"
		if len(many) > 0 {
			noun = many[0]
		}
	}
	return strconv.FormatInt(int64(count), 10) + " " + noun
}
