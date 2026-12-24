package postgres

import "time"

// HadBefore has another service have had a position for so long already, for whoever asks for it in vain.
func (c *Claims) HadBefore(positionID string, long time.Duration) {
	c.turn <- struct{}{}
	defer c.done()
	one := c.others[positionID]
	one.since = one.since.Add(-long)
	c.others[positionID] = one
}
