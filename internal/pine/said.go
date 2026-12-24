package pine

import "time"

// What the TA engine writes and the console reads: the words a signal is refused with, by whose start the console counts
// the refusals, and why a rule's run stopped continuing.
const (
	NotAlone  = "More than one rule is live on %s: none of them sends"
	NotSource = "TradingView's signals trade %s (trade.config.signal_sources): the engine sends it none"
	TooOld    = "The bar closed %s s ago, more than %d s"
	StaleFeed = "The Capital.com feed is stale"
	NoSender  = "No way to send signals"
	NotTaken  = "Not a signal the web server takes: %s"
	// CloseWithEntry is why a close raised on the bar of an entry is not sent.
	CloseWithEntry = closeWithEntry

	ForHeap       = "heap"     // of its runner: a larger one holds it
	ForDifference = "differed" // a whole run gave otherwise, or failed
	ForRunner     = "runner"   // its runner let it go for a reason of its own

	// EngineTick is the time between two ticks of the engine.
	EngineTick = 10 * time.Second
)
