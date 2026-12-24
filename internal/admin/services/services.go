// Package services is the admin's way to WATA's other services, through what each of them offers anyone inside: the web
// server's store of signals, the watchlist manager's health and its choice of a turbo, RabbitMQ's queues.
package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rabbit"
)

const (
	patience    = 3 * time.Second
	opsPatience = 5 * time.Second
	keep        = 5 * time.Second
	// managementPort is where RabbitMQ says how its queues are.
	managementPort = "15672"
)

// Services are WATA's others, as the configuration says where they are.
type Services struct {
	client *ask.Client
	log    *slog.Logger

	webServer string
	// token reads the one the web server's inside is open to. It is kept until it is refused.
	token func(ctx context.Context) (string, error)
	mu    sync.Mutex
	kept  string

	watchlist    string
	WatchlistOn  bool
	Directions   []string // that the watchlist holds turbos for
	rabbit       rabbit.Server
	ops          *rabbit.Publisher
	managementAt string
}

// New reads where they are.
func New(c *config.Config, token func(ctx context.Context) (string, error), log *slog.Logger, options ...ask.Option) *Services {
	server := rabbit.FromConfig(c, log)
	host, _, _ := strings.Cut(server.Host, ":")
	s := &Services{
		client: ask.New(patience, keep, options...), log: log, token: token,
		webServer:    strings.TrimRight(c.Text("trade.config.signal_polling.service_url", "http://web_server1:80"), "/"),
		watchlist:    strings.TrimRight(c.Text("trade.config.watchlist_manager.service_url", "http://watchlist_manager1:8081"), "/"),
		WatchlistOn:  c.On("trade.config.watchlist_manager.enabled", true), // on unless false, as the trader reads it
		Directions:   []string{"long", "short"},
		rabbit:       server,
		ops:          server.Publisher(rabbit.Ops),
		managementAt: "http://" + host + ":" + managementPort,
	}
	if set, is := c.Value("trade.config.watchlist_manager.directions").([]any); is {
		s.Directions = nil
		for _, direction := range set {
			s.Directions = append(s.Directions, pytext.Str(direction))
		}
	}
	return s
}

// Close closes what is open towards them.
func (s *Services) Close() {
	s.client.Close()
	s.ops.Close()
}

// askWebServer asks the web server with its token, read again once when it is refused: it may just have changed.
func (s *Services) askWebServer(ctx context.Context, request ask.Request) (*ask.Answer, error) {
	request.URL = s.webServer + request.URL
	for again := range 2 {
		token, err := s.heldToken(ctx)
		if err != nil {
			return nil, err
		}
		request.Headers = map[string]string{"Authorization": "Bearer " + token}
		answer, err := s.client.Do(ctx, request)
		if err != nil {
			return nil, refuse.Unavailablef("web_server: %w", err)
		}
		if answer.Status == http.StatusUnauthorized && again == 0 {
			s.forget(token)
			continue
		}
		if err := answer.Refused(); err != nil {
			return nil, refuse.Unavailablef("web_server: %w", err)
		}
		return answer, nil
	}
	panic("unreachable")
}

func (s *Services) heldToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept == "" {
		token, err := s.token(ctx)
		if err != nil {
			return "", err
		}
		s.kept = token
	}
	return s.kept, nil
}

func (s *Services) forget(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept == token {
		s.kept = ""
	}
}

// LatestSignals are those in the web server's store, the newest of each index.
func (s *Services) LatestSignals(ctx context.Context) ([]*pyjson.Object, error) {
	answer, err := s.askWebServer(ctx, ask.Request{Method: http.MethodGet, URL: "/latest-signals"})
	if err != nil {
		return nil, err
	}
	read, err := answer.Read()
	list, _ := read.([]any)
	signals := make([]*pyjson.Object, 0, len(list))
	for _, one := range list {
		if signal, is := one.(*pyjson.Object); is {
			signals = append(signals, signal)
		}
	}
	return signals, err
}

// SendSignal gives the web server a signal, as the scheduler does, and gives the id it is stored under.
func (s *Services) SendSignal(ctx context.Context, signal *pyjson.Object) (id string, err error) {
	answer, err := s.askWebServer(ctx, ask.Request{Method: http.MethodPost, URL: "/internal/signal", JSON: signal})
	if err != nil {
		return "", err
	}
	stored, err := answer.Object()
	id, _ = stored.Get("signal_uuid").(string)
	return id, err
}

// WebhookState is where the web server takes each index's signals from since its start, and the alerts it has answered
// without storing them; nil from one that does not say it.
func (s *Services) WebhookState(ctx context.Context) (*pyjson.Object, error) {
	answer, err := s.askWebServer(ctx, ask.Request{Method: http.MethodGet, URL: "/internal/webhook"})
	if ask.StatusOf(err) == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return answer.Object()
}

// WatchlistHealth is what the watchlist manager says of itself, which it says with a refusal while it warms up.
func (s *Services) WatchlistHealth(ctx context.Context) (*pyjson.Object, error) {
	answer, err := s.client.Do(ctx, ask.Request{Method: http.MethodGet, URL: s.watchlist + "/healthz"})
	if err != nil {
		return nil, refuse.Unavailablef("watchlist_manager: %w", err)
	}
	said, err := answer.Read()
	if err != nil {
		return nil, refuse.Unavailablef("watchlist_manager: %w", err)
	}
	health, _ := said.(*pyjson.Object)
	if !health.Has("ready") {
		return nil, refuse.Unavailablef("watchlist_manager: unexpected answer (HTTP %d)", answer.Status)
	}
	return health, nil
}

// WatchlistBest is the turbo the trader would buy now for an index and a direction, nil when none is held.
func (s *Services) WatchlistBest(ctx context.Context, index, direction string) (*pyjson.Object, error) {
	answer, err := s.client.Do(ctx, ask.Request{
		Method: http.MethodGet, URL: s.watchlist + "/watchlist/best", Query: url.Values{"indice": {index}, "direction": {direction}},
	})
	if err == nil && answer.Status == http.StatusNotFound {
		return nil, nil
	}
	if err == nil {
		err = answer.Refused()
	}
	if err != nil {
		return nil, refuse.Unavailablef("watchlist_manager: %w", err)
	}
	best, err := answer.Object()
	if err != nil {
		return nil, refuse.Unavailablef("watchlist_manager: %w", err)
	}
	return best, nil
}

// Queue is how one of RabbitMQ's is.
type Queue struct {
	Name      string
	Declared  bool // not while nothing has published to it nor consumed it
	Messages  int64
	Consumers int64
}

// Object is the queue as the console shows it.
func (q Queue) Object() *pyjson.Object {
	return pyjson.Obj("name", q.Name, "declared", q.Declared, "messages", q.Messages, "consumers", q.Consumers)
}

// Queues are the operations' and Telegram's, by RabbitMQ's own account.
func (s *Services) Queues(ctx context.Context) ([]Queue, error) {
	var queues []Queue
	for _, queue := range []rabbit.Queue{rabbit.Ops, rabbit.Telegram} {
		answer, err := s.client.Do(ctx, ask.Request{
			Method: http.MethodGet, URL: s.managementAt + "/api/queues/%2F/" + queue.Name, User: s.rabbit.User, Password: s.rabbit.Password,
		})
		switch {
		case err != nil:
			return nil, refuse.Unavailablef("rabbitmq: %w", err)
		case answer.Status == http.StatusNotFound:
			queues = append(queues, Queue{Name: queue.Name})
			continue
		case answer.Status != http.StatusOK:
			return nil, refuse.Unavailablef("rabbitmq: HTTP %d", answer.Status)
		}
		said, err := answer.Object()
		if err != nil {
			return nil, err
		}
		messages, _ := pyjson.Whole(said.Get("messages"))
		consumers, _ := pyjson.Whole(said.Get("consumers"))
		queues = append(queues, Queue{queue.Name, true, messages, consumers})
	}
	return queues, nil
}

// PublishOps asks something of the position monitor, by the queue of the operations.
func (s *Services) PublishOps(ctx context.Context, message *pyjson.Object) error {
	ctx, cancel := context.WithTimeout(ctx, opsPatience)
	defer cancel()
	if err := s.ops.Publish(ctx, pyjson.MustMarshal(message, pyjson.Style{})); err != nil {
		return queueRefused(err)
	}
	s.log.Info(fmt.Sprintf("Send message to channel %s, message %s", rabbit.Ops.Name, pytext.Str(message)))
	return nil
}

// queueRefused says once that it is RabbitMQ, then what went wrong, a wait that ran out as Python names it.
func queueRefused(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return refuse.Unavailablef("rabbitmq: TimeoutError")
	}
	if cause := errors.Unwrap(err); cause != nil {
		err = cause // without the publisher's own "rabbitmq: <queue>: "
	}
	return refuse.Unavailablef("rabbitmq: %w", err)
}
