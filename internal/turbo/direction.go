package turbo

// Direction is what a turbo bets on, and what an entry asks for.
type Direction string

// The two of them: Long gains as the index rises, Short as it falls.
const (
	Long  Direction = "long"
	Short Direction = "short"
)

// Directions are both, in the order they are always read and written.
var Directions = [...]Direction{Long, Short}

// Known says whether d is one of the two.
func (d Direction) Known() bool { return d == Long || d == Short }

// Other is the direction an entry turns against: the positions it sells before it buys.
func (d Direction) Other() Direction {
	if d == Long {
		return Short
	}
	return Long
}

// sign is how the turbo's bid follows the index: with it, or against it.
func (d Direction) sign() float64 {
	if d == Short {
		return -1
	}
	return 1
}
