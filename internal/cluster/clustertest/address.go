// Package clustertest is what the tests of several servers on one machine share.
package clustertest

import (
	"math/rand/v2"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
)

// The ports that Address chooses from: under those that a system hands out by itself, from 32768 on a Linux and from 49152 on
// a Mac, to who listens at port 0 and to each connection that is opened.
const first, many = 20_000, 12_000

// next is where the next port is looked for: after the last one given, and from a place of its own in each process.
var next atomic.Int64

func init() { next.Store(rand.Int64N(many)) }

// Address is where a made-up server may listen, later and again once it was stopped. A port that the system chose, given back
// until the server listens there, may be anyone's by then.
func Address(t *testing.T) string {
	t.Helper()
	for range many {
		address := net.JoinHostPort("127.0.0.1", strconv.FormatInt(first+next.Add(1)%many, 10))
		free, err := new(net.ListenConfig).Listen(t.Context(), "tcp", address)
		if err != nil {
			continue // somebody is there
		}
		_ = free.Close()
		return address
	}
	t.Fatal("No port is free for a made-up server.")
	return ""
}
