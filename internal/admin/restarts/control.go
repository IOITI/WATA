// Package restarts is WATA's services on the console's System page: each container as the control service has it, the
// changes saved that it does not run with yet, what holds its restart back, and the restarts the operator asks, one service
// after the other, each once the one before is at work again.
package restarts

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	patience = 15 * time.Second
	keep     = 5 * time.Second
	// recent is how old an answer of the control service may be for what every page asks as it opens.
	recent = 10 * time.Second
)

// Control is the way to the control service. It holds Docker's socket, so that the console never does: it says what each of
// WATA's containers is doing, and restarts one.
type Control struct {
	client  *ask.Client
	address string
	token   string // the path of its file

	mu   sync.Mutex
	last []*pyjson.Object // the containers as it said them last
	at   time.Time        // when; zero for never, and once a restart was asked
}

// NewControl is the way to this WATA's.
func NewControl(options ...ask.Option) *Control {
	address, token := here()
	return &Control{client: ask.New(patience, keep, options...), address: address, token: token}
}

// Close closes what is open towards it.
func (c *Control) Close() { c.client.Close() }

// There says whether this console was given the token: it was started with the control service.
func (c *Control) There() bool { return jsonfile.There(c.token) }

func (c *Control) ask(ctx context.Context, method, path string) (*ask.Answer, error) {
	token, err := os.ReadFile(c.token)
	if err != nil {
		kind, _ := pytext.OSErrorKind(err)
		return nil, refuse.Unavailablef("control service: no token (%s)", kind)
	}
	answer, err := c.client.Do(ctx, ask.Request{
		Method: method, URL: c.address + path, Headers: map[string]string{"Authorization": "Bearer " + pytext.Strip(string(token))},
	})
	if silent, is := errors.AsType[*ask.Unanswered](err); is {
		return nil, refuse.Unavailablef("control service: %s", silent.Kind)
	}
	return answer, err
}

// Services are WATA's containers: whether each runs, since when, how often it started again by itself, the restart asked
// last. It is the last answer again when that is no older than said.
func (c *Control) Services(ctx context.Context, within time.Duration) ([]*pyjson.Object, error) {
	c.mu.Lock()
	last, at := c.last, c.at
	c.mu.Unlock()
	if within > 0 && !at.IsZero() && time.Since(at) <= within {
		return last, nil
	}
	answer, err := c.ask(ctx, http.MethodGet, "/services")
	if err != nil {
		return nil, err
	}
	if answer.Status != http.StatusOK {
		return nil, refuse.Unavailablef("control service answered %d", answer.Status)
	}
	said, err := answer.Object()
	if err != nil {
		return nil, err
	}
	if !said.Has("services") {
		return nil, errors.New("the control service names no service")
	}
	found := said.Objects("services")
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last, c.at = found, time.Now()
	return found, nil
}

// Restart asks for a service's. The control service does it by itself: this gives what it says as it takes it, or its
// refusal in its own words.
func (c *Control) Restart(ctx context.Context, service string) (*pyjson.Object, error) {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
	answer, err := c.ask(ctx, http.MethodPost, "/services/"+service+"/restart")
	if err != nil {
		return nil, err
	}
	if answer.Status == http.StatusAccepted {
		return answer.Object()
	}
	if said, err := answer.Object(); err == nil && pyjson.Truthy(said.Get("detail")) {
		return nil, errors.New(pytext.Str(said.Get("detail")))
	}
	return nil, errors.New(pytext.Decode(answer.Body))
}
