package operator

import (
	"sync"
	"time"
)

const (
	mostFailures = 5
	lockout      = 15 * time.Minute
	mostClients  = 10_000 // that are remembered for their failures
	busyWait     = 1      // seconds, for a client refused for the attempts it has under way
)

// Throttle locks a client out for a while once it has failed to sign in too many times in a row.
//
// Checking a password takes time, so an attempt is admitted first and counts as a failure until it is released: sent all
// at once, attempts would otherwise all be read against the failures counted before any of them.
type Throttle struct {
	mu      sync.Mutex
	clients map[string]client
	trying  map[string]int
}

type client struct {
	failures int
	until    time.Time // it is locked out
}

// Admit is 0 when the client may try now, its attempt then under way until Release, or the seconds it has to wait.
func (t *Throttle) Admit(address string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	one := t.clients[address]
	if left := time.Until(one.until); left > 0 {
		return int(left/time.Second) + 1
	}
	if one.failures+t.trying[address] >= mostFailures {
		return busyWait
	}
	if t.trying == nil {
		t.trying = map[string]int{}
	}
	t.trying[address]++
	return 0
}

// Release ends an attempt that was admitted, once it was counted as a failure or a success.
func (t *Throttle) Release(address string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.trying[address] > 1 {
		t.trying[address]--
	} else {
		delete(t.trying, address)
	}
}

// Failed counts a failure. It says whether that locks the client out.
func (t *Throttle) Failed(address string) (locked bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	one, known := t.clients[address]
	if one.failures++; one.failures >= mostFailures {
		one, locked = client{until: time.Now().Add(lockout)}, true
	}
	if t.clients == nil || !known && len(t.clients) >= mostClients {
		t.clients = map[string]client{}
	}
	t.clients[address] = one
	return locked
}

// Succeeded forgets a client's failures.
func (t *Throttle) Succeeded(address string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.clients, address)
}
