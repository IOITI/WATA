package monitor

import (
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
)

// index is the newest quote of the index that positions are judged on between Saxo's quotes: its middle price, and when
// the Capital.com feed received it. The feed's messages come to it on their own, each in the place of the one before.
type index struct {
	epic string
	now  func() float64

	mu       sync.Mutex // the price and its moment are written and read together
	price    float64
	at       float64 // 0 before the first
	received int
}

// key is what the feed's quotes of the index are sent under.
func (x *index) key() string { return "capital." + x.epic + ".quote" }

// take reads one of the feed's messages, and keeps it when it is a newer quote of the index.
func (x *index) take(body []byte) {
	value, err := pyjson.Unmarshal(body)
	message, is := value.(*pyjson.Object)
	if err != nil || !is || message.Get("type") != "quote" || message.Get("ref") != "capital/"+x.epic {
		return
	}
	bid, priced := pyjson.Number(message.Get("bid"))
	ask, asked := pyjson.Number(message.Get("ask"))
	if !priced || !asked || !(bid > 0) || !(ask > 0) {
		return
	}
	// When the feed received it, on this server's clock too: never later than now.
	at := x.now()
	if received, is := pyjson.Number(message.Get("rx")); is {
		at = min(at, received/1000)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.received > 0 && at < x.at {
		return
	}
	x.price, x.at = (bid+ask)/2, at
	x.received++
}

// latest is the newest price and when it was received; not known before the first, nor without an index to follow.
func (x *index) latest() (price, at float64, known bool) {
	if x == nil {
		return 0, 0, false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.price, x.at, x.received > 0
}

// count is how many quotes were kept since the start.
func (x *index) count() int {
	if x == nil {
		return 0
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.received
}
