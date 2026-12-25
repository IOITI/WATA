package control

import (
	"math"
	"slices"
	"time"
)

// service is one of WATA's, by the id of its entry in the console's health, and its container.
type service struct {
	id, container string
	trades        bool // it trades, or decides when to
}

// services are those that may be restarted, and nothing else is: neither PostgreSQL, RabbitMQ and Traefik, nor the backups
// and this service itself. None of these reads config.json, and one of them restarted from a page would stop everything at
// once. A test holds the list to the compose file (internal/architecture).
var services = []service{
	{"web_server", "web_server1", true},
	{"trader", "trader1", true},
	{"position_monitor", "position_monitor1", true},
	{"scheduler", "scheduler1", true},
	{"telegram", "telegram1", false},
	{"watchlist_manager", "watchlist_manager1", true},
	{"admin", "admin1", false},
	{"price_recorder", "price_recorder1", false},
	{"capital_feed", "capital_feed1", false},
	{"ta_engine", "ta_engine1", false},
}

// Containers are the services that may be restarted, each with its container.
func Containers() map[string]string {
	containers := map[string]string{}
	for _, one := range services {
		containers[one.id] = one.container
	}
	return containers
}

// Trades says whether a service trades, or decides when to.
func Trades(id string) bool {
	one, _ := named(id)
	return one.trades
}

func named(id string) (service, bool) {
	at := slices.IndexFunc(services, func(s service) bool { return s.id == id })
	if at < 0 {
		return service{}, false
	}
	return services[at], true
}

const (
	// What trades is restarted once in five minutes and three times an hour at most, whoever asks: a position monitor
	// restarted in a loop is, most of the time, a position that nobody watches.
	tradingGap    = 5 * time.Minute
	tradingAnHour = 3
	othersAnHour  = 12
)

// wait is how many seconds a service waits before it may be restarted again, 0 when it may be now. Its past restarts are
// in their order.
func (s service) wait(past []time.Time, now time.Time) int {
	since := func(last int) time.Duration { return now.Sub(past[len(past)-last]) }
	past = slices.DeleteFunc(slices.Clone(past), func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	most, longest := othersAnHour, time.Duration(0)
	if s.trades {
		most = tradingAnHour
		if len(past) > 0 {
			longest = tradingGap - since(1)
		}
	}
	if len(past) >= most {
		longest = max(longest, time.Hour-since(most))
	}
	return int(math.Ceil(max(longest, 0).Seconds()))
}
