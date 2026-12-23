package operator

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pytext"
)

const (
	lookupEvery  = 30 * time.Second
	lookupWithin = 5 * time.Second
)

// Proxies are the reverse proxies that are believed when they say where a request comes from: addresses, networks, or
// names. A name is looked up again on a timer, never while a request waits: a container that is made again, as Traefik's,
// gets another address.
type Proxies struct {
	networks []netip.Prefix
	names    []string
	lookup   func(ctx context.Context, name string) ([]netip.Addr, error)
	log      *slog.Logger

	mu    sync.Mutex
	found map[string][]netip.Addr
	lost  map[string]bool // the names that had no answer the last time, each said once
}

// NewProxies are those of the configuration.
func NewProxies(hosts []string, log *slog.Logger) *Proxies {
	p := &Proxies{log: log, found: map[string][]netip.Addr{}, lost: map[string]bool{}}
	p.lookup = func(ctx context.Context, name string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
	}
	for _, host := range hosts {
		host = strings.TrimSpace(host)
		if network, err := netip.ParsePrefix(host); err == nil {
			p.networks = append(p.networks, network.Masked())
		} else if address, err := netip.ParseAddr(host); err == nil {
			p.networks = append(p.networks, netip.PrefixFrom(address, address.BitLen()))
		} else if host != "" {
			p.names = append(p.names, host)
		}
	}
	return p
}

func (p *Proxies) believed(host string) bool {
	address, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	address = address.Unmap()
	if slices.ContainsFunc(p.networks, func(network netip.Prefix) bool { return network.Contains(address) }) {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, known := range p.found {
		if slices.Contains(known, address) {
			return true
		}
	}
	return false
}

// Address is where a request comes from. What X-Forwarded-For says is only believed of a proxy, which adds the address
// it saw at its end: the one a browser cannot make up. Anything else that reaches this port, another container, is known
// by its own.
func (p *Proxies) Address(r *http.Request) string {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = "unknown"
	}
	if said := r.Header.Get("X-Forwarded-For"); said != "" && p.believed(peer) {
		return strings.TrimSpace(said[strings.LastIndex(said, ",")+1:])
	}
	return peer
}

// Follow looks the names up now, then on a timer, until ctx ends.
func (p *Proxies) Follow(ctx context.Context) {
	if len(p.names) == 0 {
		return
	}
	for {
		p.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(lookupEvery):
		}
	}
}

func (p *Proxies) look(ctx context.Context) {
	for _, name := range p.names {
		looking, cancel := context.WithTimeout(ctx, lookupWithin)
		found, err := p.lookup(looking, name)
		cancel()
		if ctx.Err() != nil {
			return
		}
		p.learnt(name, found, err)
	}
}

func (p *Proxies) learnt(name string, found []netip.Addr, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		if !p.lost[name] {
			p.lost[name] = true
			// The proxy may just be starting again.
			then := "its X-Forwarded-For header is ignored until it resolves"
			if len(p.found[name]) > 0 {
				then = "its last known address is kept"
			}
			p.log.Warn(fmt.Sprintf("Unable to resolve the reverse proxy '%s' (%s): %s", name, pytext.Repr(err.Error()), then))
		}
		return
	}
	delete(p.lost, name)
	for i := range found {
		found[i] = found[i].Unmap()
	}
	slices.SortFunc(found, netip.Addr.Compare)
	found = slices.Compact(found)
	if known, was := p.found[name]; !was || !slices.Equal(known, found) {
		said := make([]string, len(found))
		for i, address := range found {
			said[i] = address.String()
		}
		p.log.Info(fmt.Sprintf("Reverse proxy '%s' is at %s", name, strings.Join(said, ", ")))
	}
	p.found[name] = found
}
