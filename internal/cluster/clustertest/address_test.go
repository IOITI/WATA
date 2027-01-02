package clustertest

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"testing"
)

// The cluster's tests failed now and then on a busy machine: "address already in use", a port given back being taken by another
// program's connection before the made-up server listened there.
func TestNoPortThatTheSystemHandsOutIsChosen(t *testing.T) {
	handsOut := 49_152 // on a Mac
	if said, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range"); err == nil {
		if _, err := fmt.Sscan(string(said), &handsOut); err != nil {
			t.Fatal(err)
		}
	}
	given := map[string]bool{}
	for range 200 {
		address := Address(t)
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			t.Fatal(err)
		}
		if at, err := strconv.Atoi(port); err != nil || at < 1024 || at >= handsOut {
			t.Fatalf("%s: the system hands out the ports from %d on", address, handsOut)
		}
		if given[address] {
			t.Fatalf("%s was given twice", address)
		}
		given[address] = true
	}
}

func TestAPortWhereSomebodyListensIsPassedOver(t *testing.T) {
	taken, err := new(net.ListenConfig).Listen(t.Context(), "tcp", Address(t))
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	before := next.Load()
	next.Store(before - 1)
	if address := Address(t); address == taken.Addr().String() {
		t.Errorf("%s was given though somebody listens there", address)
	}
}
