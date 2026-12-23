// Package rabbit is WATA's message queue, RabbitMQ: what the services put in it and take from it, through connections
// that come back by themselves.
//
// The library's own recovery is not used: it is new, and what must happen to a message when the connection is lost is
// a decision of each use here.
package rabbit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
)

// Queue is one of the queues the services share.
type Queue struct {
	Name string
	// Durable is whether it outlives a restart of RabbitMQ. Everyone who names a queue must say the same, or is refused.
	Durable bool
}

var (
	// Telegram holds the messages the telegram service sends: {"message": text}.
	Telegram = Queue{Name: "telegram_channel"}
	// Ops holds what is asked of the position monitor: the daily report, a position to sell.
	Ops = Queue{Name: "trading-ops", Durable: true}
)

// prices is the exchange the Capital.com feed's live quotes and bars go through: nothing of it is kept.
const prices = "wata.prices"

const (
	defaultPort = "5672"
	// handshakeTimeout is how long RabbitMQ has to take a connection.
	handshakeTimeout = 10 * time.Second
	// A connection is known to be lost after two of these without a word.
	heartbeat    = 10 * time.Second
	closeTimeout = 2 * time.Second
)

// Server is a RabbitMQ and the login to it.
type Server struct {
	Host           string // its name, with its port unless it is the usual one
	User, Password string
	Log            *slog.Logger
}

// FromConfig is the one the configuration names.
func FromConfig(c *config.Config, log *slog.Logger) Server {
	return Server{
		Host:     c.Text("rabbitmq.hostname", ""),
		User:     c.Text("rabbitmq.authentication.username", ""),
		Password: c.Text("rabbitmq.authentication.password", ""),
		Log:      logging.Named(log, "wata.rabbit"),
	}
}

func (s Server) dial(ctx context.Context) (*amqp.Connection, error) {
	host, port, err := net.SplitHostPort(s.Host)
	if err != nil {
		host, port = s.Host, defaultPort
	}
	return amqp.DialConfig("amqp://"+net.JoinHostPort(host, port)+"/", amqp.Config{
		SASL:      []amqp.Authentication{&amqp.PlainAuth{Username: s.User, Password: s.Password}},
		Vhost:     "/",
		Heartbeat: heartbeat,
		Dial: func(network, address string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
			defer cancel()
			c, err := (&net.Dialer{}).DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			// Of the handshake that follows; the library takes it away once it is over.
			deadline, _ := ctx.Deadline()
			return c, c.SetDeadline(deadline)
		},
	})
}

func hangUp(c *amqp.Connection) {
	if c != nil {
		_ = c.CloseDeadline(time.Now().Add(closeTimeout))
	}
}

func declare(ch *amqp.Channel, queue Queue) error {
	_, err := ch.QueueDeclare(queue.Name, queue.Durable, false, false, false, nil)
	return err
}

// Publisher puts messages in a queue, one at a time, each confirmed by RabbitMQ. It may be used by several goroutines.
type Publisher struct {
	server Server
	queue  Queue
	turn   chan struct{} // held by the one that publishes, with what follows

	connection *amqp.Connection
	channel    *amqp.Channel
}

// Publisher makes one. It connects at its first message.
func (s Server) Publisher(queue Queue) *Publisher {
	return &Publisher{server: s, queue: queue, turn: make(chan struct{}, 1)}
}

// Publish puts a message in the queue: nil once RabbitMQ has it. ctx says how long that may take.
func (p *Publisher) Publish(ctx context.Context, message []byte) error {
	select {
	case p.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.turn }()

	before := p.channel != nil
	err := p.publish(ctx, message)
	if err != nil && before && ctx.Err() == nil {
		// Most likely the connection was lost since the message before this one: once more, on a new one.
		p.drop()
		err = p.publish(ctx, message)
	}
	if err != nil {
		p.drop()
		return fmt.Errorf("rabbitmq: %s: %w", p.queue.Name, err)
	}
	return nil
}

func (p *Publisher) publish(ctx context.Context, message []byte) error {
	if p.channel == nil {
		if err := p.open(ctx); err != nil {
			return err
		}
	}
	confirmation, err := p.channel.PublishWithDeferredConfirm("", p.queue.Name, false, false, amqp.Publishing{Body: message})
	if err != nil {
		return err
	}
	taken, err := confirmation.WaitContext(ctx)
	if err == nil && !taken {
		err = errors.New("the message was not taken")
	}
	return err
}

func (p *Publisher) open(ctx context.Context) (err error) {
	if p.connection, err = p.server.dial(ctx); err != nil {
		return err
	}
	ch, err := p.connection.Channel()
	if err != nil {
		return err
	}
	if err := ch.Confirm(false); err != nil {
		return err
	}
	if err := declare(ch, p.queue); err != nil {
		return err
	}
	p.channel = ch
	return nil
}

func (p *Publisher) drop() {
	go hangUp(p.connection) // which nothing has to wait for
	p.connection, p.channel = nil, nil
}

// Close closes the connection, once the message being published has its answer.
func (p *Publisher) Close() {
	p.turn <- struct{}{}
	defer func() { <-p.turn }()
	hangUp(p.connection)
	p.connection, p.channel = nil, nil
}

// Broadcaster sends live prices to whoever follows them: none is confirmed, and one that nobody follows is dropped. It
// is one goroutine's.
type Broadcaster struct {
	server     Server
	connection *amqp.Connection
	channel    *amqp.Channel
}

// Broadcaster makes one. It connects at its first price.
func (s Server) Broadcaster() *Broadcaster { return &Broadcaster{server: s} }

// Send sends a price under its key, which RabbitMQ keeps for lasts at most. After a failure, the next one connects
// again: when to try is the caller's.
func (b *Broadcaster) Send(ctx context.Context, key string, message []byte, lasts time.Duration) error {
	if b.channel == nil {
		if err := b.open(ctx); err != nil {
			b.Close()
			return err
		}
	}
	err := b.channel.PublishWithContext(ctx, prices, key, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Transient,
		Expiration:   fmt.Sprint(lasts.Milliseconds()),
		Body:         message,
	})
	if err != nil {
		b.Close()
	}
	return err
}

func (b *Broadcaster) open(ctx context.Context) (err error) {
	if b.connection, err = b.server.dial(ctx); err != nil {
		return err
	}
	ch, err := b.connection.Channel()
	if err != nil {
		return err
	}
	if err := declarePrices(ch); err != nil {
		return err
	}
	b.channel = ch
	return nil
}

func declarePrices(ch *amqp.Channel) error {
	return ch.ExchangeDeclare(prices, amqp.ExchangeTopic, false, false, false, false, nil)
}

// Close closes the connection.
func (b *Broadcaster) Close() {
	hangUp(b.connection)
	b.connection, b.channel = nil, nil
}
