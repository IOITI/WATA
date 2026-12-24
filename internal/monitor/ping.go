package monitor

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/pause"
)

const (
	pingEvery  = time.Minute
	pingWithin = 10 * time.Second
	pingKeep   = 5 * time.Second
	// heardWithin is how long after the last word of Saxo's stream the monitor still says that it hears.
	heardWithin = 2 * time.Minute
)

// ping tells a watcher outside, every minute, that the monitor hears from Saxo. The watcher alerts by itself once the
// pings stop, which nothing on this server can do when the server, its network or its queue is down. report hears how each
// went, for the page of the credentials.
//
// The address is a secret of its own, by which anyone could ping in WATA's name: no line gives it.
func (m *monitor) ping(ctx context.Context, address string, report func(ok bool, detail string)) {
	client := ask.New(pingWithin, pingKeep)
	defer client.Close()
	for pause.For(ctx, pingEvery) == nil {
		if !m.hears() {
			continue
		}
		answer, err := client.Do(ctx, ask.Request{Method: http.MethodGet, URL: address})
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			kind := broker.Kind(err)
			m.main.Warn("The heartbeat ping failed: " + kind)
			report(false, "No answer ("+kind+")")
		default:
			report(answer.Status < http.StatusBadRequest, fmt.Sprintf("Answered %d", answer.Status))
		}
	}
}

func (m *monitor) hears() bool {
	last := m.stream.LastHeard()
	return m.stream.Connected() && !last.IsZero() && time.Since(last) < heardWithin
}
