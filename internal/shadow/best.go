package shadow

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

// The watchlist managers are asked the same question at the same moment, as the trader asks it: the best turbo of an
// index, one way. Asking changes nothing on the live one.

// Best compares what the two answer.
type Best struct {
	Live   string // the live watchlist manager, as the trader is given it
	Shadow string // the address the shadow's listens at: 127.0.0.1:port
	// Indices are those the trader takes.
	Indices []string
	// Open says whether a turbo may be bought at a moment: they are asked in those hours alone.
	Open     func(time.Time) bool
	Log      *slog.Logger
	Compared func(ctx context.Context, what string, same bool, live, shadow, not string)

	toShadow, toLive http.Client
}

const (
	askedEvery = 30 * time.Second
	awaited    = time.Second // between two looks for the shadow's first search to be done
)

// Run asks until ctx ends: first once the shadow's answers, then every 30 s.
func (b *Best) Run(ctx context.Context) error {
	if err := Loopback(b.Shadow); err != nil {
		return err
	}
	b.toShadow, b.toLive = local(b.Shadow), outward(askedAt)
	wait, serving := awaited, false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		if !serving {
			if _, err := get(ctx, &b.toShadow, "http://"+b.Shadow+"/healthz"); err != nil {
				continue
			}
			serving, wait = true, askedEvery
		}
		if !b.Open(pytime.Now()) {
			continue
		}
		for _, index := range b.Indices {
			for _, way := range turbo.Directions {
				b.ask(ctx, index, string(way))
			}
		}
	}
}

// get reads an answer and its status. It is the only request these make.
func get(ctx context.Context, client *http.Client, address string) (answer, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return answer{}, err
	}
	response, err := client.Do(request)
	if err != nil {
		return answer{}, err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return answer{response.StatusCode, content}, err
}

type answer struct {
	status int
	body   []byte
}

// pick is the turbo one of them would buy.
type pick struct {
	uic      string // "" for none
	bid, ask string
	age      string
	old      bool
}

func (p pick) shown() string {
	if p.uic == "" {
		return "no turbo"
	}
	return fmt.Sprintf("turbo %s at %s / %s, priced %s", p.uic, p.bid, p.ask, p.age)
}

func picked(a answer, now time.Time) (pick, error) {
	if a.status == http.StatusNotFound {
		return pick{}, nil
	}
	if a.status != http.StatusOK {
		return pick{}, fmt.Errorf("it answered %d", a.status)
	}
	value, err := pyjson.Unmarshal(a.body)
	if err != nil {
		return pick{}, err
	}
	object, is := value.(*pyjson.Object)
	if !is {
		return pick{}, fmt.Errorf("it answered no object")
	}
	chosen, kept := object.In("selected_instrument"), object.In("watchlist")
	p := pick{
		uic: pytext.Str(chosen.Get("uic")), bid: pytext.Str(chosen.Get("latest_bid")), ask: pytext.Str(chosen.Get("latest_ask")),
		age: "at no known moment", old: kept.Get("stale") == true,
	}
	if at, err := pytime.Strptime(kept.Text("price_last_updated_at"), "%Y-%m-%dT%H:%M:%SZ"); err == nil {
		p.age = fmt.Sprintf("%.0f s before", now.Sub(at).Seconds())
	}
	return p, nil
}

func (b *Best) ask(ctx context.Context, index, way string) {
	query := "/watchlist/best?" + url.Values{"indice": {index}, "direction": {way}}.Encode()
	var live, mine answer
	var liveErr, mineErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		live, liveErr = get(ctx, &b.toLive, b.Live+query)
	}()
	mine, mineErr = get(ctx, &b.toShadow, "http://"+b.Shadow+query)
	<-done
	if ctx.Err() != nil {
		return
	}
	now, what := pytime.Now(), index+" "+way
	a, errA := picked(live, now)
	if liveErr != nil || errA != nil {
		b.Compared(ctx, what, false, "", "", "the live watchlist manager gave no answer")
		return
	}
	s, errS := picked(mine, now)
	if mineErr != nil || errS != nil {
		b.Compared(ctx, what, false, "", "", "the shadow's watchlist manager gave no answer")
		return
	}
	if a.old || s.old {
		b.Compared(ctx, what, false, "", "", "the prices of one of the two were old then")
		return
	}
	b.Compared(ctx, what, a.uic == s.uic, a.shown(), s.shown(), "")
}
