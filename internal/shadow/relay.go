package shadow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// The relay beside the web server: it asks the live one for what is new as the trader does, which takes nothing away,
// hands each signal to the shadow's, then sets what both say they keep side by side.
//
// Whatever it is told, it can only read the live one (one function, which makes a GET) and only write to this machine's
// shadow (a client that dials nothing but it): a signal posted to the live web server would be traded.

// Relay is what it is made of.
type Relay struct {
	Live   string // the live web server, as the trader is given it
	Shadow string // the address the shadow's listens at: 127.0.0.1:port
	Token  func() (string, error)
	Log    *slog.Logger
	// Compared keeps a verdict.
	Compared func(ctx context.Context, what string, same bool, live, shadow, not string)

	toShadow http.Client
	toLive   http.Client
}

// Loopback refuses a shadow's address that is not this machine's own.
func Loopback(address string) error {
	host, port, err := net.SplitHostPort(address)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() || port == "" || port == "0" {
		return fmt.Errorf("the shadow's web server listens on this machine alone, as 127.0.0.1:8089, not %q", address)
	}
	return nil
}

// local is a client that reaches this machine's shadow, whatever the request says.
func local(address string) http.Client {
	return http.Client{Timeout: askedAt, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}}
}

// outward is a client to read a live service with: it is never sent elsewhere.
func outward(within time.Duration) http.Client {
	return http.Client{Timeout: within, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("the live service sends nowhere else")
	}}
}

const (
	polledFor = 20 * time.Second
	askedAt   = 10 * time.Second // beyond the poll's own wait
)

// Run relays until ctx ends.
func (r *Relay) Run(ctx context.Context) error {
	if err := Loopback(r.Shadow); err != nil {
		return err
	}
	r.toShadow, r.toLive = local(r.Shadow), outward(polledFor+askedAt)
	after, failing := int64(0), false
	for ctx.Err() == nil {
		found, err := r.live(ctx, "?after="+strconv.FormatInt(after, 10)+"&wait_ms="+strconv.FormatInt(polledFor.Milliseconds(), 10))
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			if !failing {
				r.Log.Warn("The live web server gives no answer to the relay: " + err.Error())
			}
			failing = true
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			continue
		}
		failing = false
		slices.SortFunc(found, func(a, b *pyjson.Object) int { return int(seqOf(a) - seqOf(b)) })
		// The live one started again counts from 1 once more.
		if len(found) > 0 {
			after = 0
		}
		for _, one := range found {
			after = max(after, seqOf(one))
			r.hand(ctx, one)
		}
	}
	return nil //nolint:nilerr // it ends once it is told to
}

func seqOf(signal *pyjson.Object) int64 {
	n, _ := pyjson.Whole(signal.Get("seq"))
	return n
}

// ownOfEach is what each web server makes by itself.
var ownOfEach = []string{"signal_uuid", "received_timestamp", "seq"}

func shownSignal(signal *pyjson.Object) string {
	if signal == nil {
		return "none"
	}
	kept := &pyjson.Object{}
	for name := range signal.Keys() {
		if !slices.Contains(ownOfEach, name) {
			kept.Set(name, signal.Get(name))
		}
	}
	return string(pyjson.MustMarshal(kept, pyjson.Style{}))
}

func ofIndex(all []*pyjson.Object, index string) *pyjson.Object {
	for _, one := range all {
		if one.Text("indice") == index {
			return one
		}
	}
	return nil
}

// hand gives the shadow a signal the live one keeps, then compares what both keep for its index.
func (r *Relay) hand(ctx context.Context, signal *pyjson.Object) {
	brought := &pyjson.Object{}
	for _, name := range []string{"action", "indice", "signal_timestamp", "alert_timestamp", "confidence"} {
		if value := signal.Get(name); value != nil {
			brought.Set(name, value)
		}
	}
	index := signal.Text("indice")
	what := fmt.Sprintf("%s %s of %s", index, signal.Text("action"), signal.Text("signal_timestamp"))
	if _, err := r.shadow(ctx, http.MethodPost, "/internal/signal", pyjson.MustMarshal(brought, pyjson.Style{})); err != nil {
		r.Compared(ctx, what, false, "", "", "the shadow's web server did not take the signal: "+err.Error())
		return
	}
	live, err := r.live(ctx, "")
	if err != nil {
		r.Compared(ctx, what, false, "", "", "the live web server could not be asked what it keeps")
		return
	}
	mine, err := r.shadow(ctx, http.MethodGet, "/latest-signals", nil)
	if err != nil {
		r.Compared(ctx, what, false, "", "", "the shadow's web server could not be asked what it keeps")
		return
	}
	held := ofIndex(live, index)
	if held != nil && seqOf(held) > seqOf(signal) {
		r.Compared(ctx, what, false, "", "", "a newer signal had already taken its place")
		return
	}
	a, b := shownSignal(held), shownSignal(ofIndex(mine, index))
	r.Compared(ctx, what, a == b, a, b, "")
}

// live reads the live web server's signals. It is the only request ever made of it.
func (r *Relay) live(ctx context.Context, query string) ([]*pyjson.Object, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(r.Live, "/")+"/latest-signals"+query, nil)
	if err != nil {
		return nil, err
	}
	return r.asked(&r.toLive, request)
}

func (r *Relay) shadow(ctx context.Context, method, path string, body []byte) ([]*pyjson.Object, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://"+r.Shadow+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	return r.asked(&r.toShadow, request)
}

func (r *Relay) asked(client *http.Client, request *http.Request) ([]*pyjson.Object, error) {
	token, err := r.Token()
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	answer, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	content, err := io.ReadAll(io.LimitReader(answer.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("it answered %d", answer.StatusCode)
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, err
	}
	list, _ := value.([]any)
	var found []*pyjson.Object
	for _, one := range list {
		if object, is := one.(*pyjson.Object); is {
			found = append(found, object)
		}
	}
	return found, nil
}
