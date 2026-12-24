// Package rabbit is WATA's message queue, RabbitMQ: what the services put in it and take from it, through connections
// that come back by themselves.
//
// The library's own recovery is not used: it is new, and what must happen to a message when the connection is lost is
// a decision of each use here.
package rabbit

import (
	"cmp"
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
	// openTimeout is how long RabbitMQ has to take a connection and to make what is asked on it.
	openTimeout = 10 * time.Second
	// A connection is known to be lost after two of these without a word.
	heartbeat    = 10 * time.Second
	closeTimeout = 2 * time.Second
)

// Server is a RabbitMQ and the login to it.
type Server struct {
	Host           string // its name, with its port unless it is the usual one
	User, Password string
	Log            *slog.Logger

	openWithin time.Duration // openTimeout when 0; a test has less time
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

// link is an open connection to RabbitMQ, with its one channel.
//
// The library knows no context: it waits for RabbitMQ's answer as long as the connection lives. So the wire under it is
// kept here, to be cut when an answer has waited long enough.
type link struct {
	connection *amqp.Connection
	channel    *amqp.Channel
	wire       net.Conn
}

// connect opens a link, on whose channel ready makes what is needed: all of it before ctx ends, and within openTimeout.
func (s Server) connect(ctx context.Context, ready func(*amqp.Channel) error) (*link, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(s.openWithin, openTimeout))
	defer cancel()
	host, port, err := net.SplitHostPort(s.Host)
	if err != nil {
		host, port = s.Host, defaultPort
	}
	address := net.JoinHostPort(host, port)
	wire, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	l := &link{wire: wire}
	err = l.during(ctx, func() (err error) {
		l.connection, err = amqp.DialConfig("amqp://"+address+"/", amqp.Config{
			SASL:      []amqp.Authentication{&amqp.PlainAuth{Username: s.User, Password: s.Password}},
			Vhost:     "/",
			Heartbeat: heartbeat,
			Dial:      func(string, string) (net.Conn, error) { return wire, nil },
		})
		if err != nil {
			return err
		}
		if l.channel, err = l.connection.Channel(); err != nil {
			return err
		}
		return ready(l.channel)
	})
	if err != nil {
		go l.hangUp() // which nothing has to wait for
		return nil, err
	}
	return l, nil
}

// during runs do, which waits for RabbitMQ, until ctx ends: the link is cut then, and do fails.
func (l *link) during(ctx context.Context, do func() error) error {
	over := context.AfterFunc(ctx, l.cut)
	err := do()
	if !over() && err != nil {
		return ctx.Err()
	}
	return err
}

func (l *link) cut() { _ = l.wire.Close() }

// hangUp closes a link as RabbitMQ expects it, and cuts it if that takes longer than closeTimeout.
func (l *link) hangUp() {
	if l == nil {
		return
	}
	defer time.AfterFunc(closeTimeout, l.cut).Stop()
	if l.connection != nil {
		_ = l.connection.Close()
	}
	l.cut()
}

func declare(ch *amqp.Channel, queue Queue) error {
	_, err := ch.QueueDeclare(queue.Name, queue.Durable, false, false, false, nil)
	return err
}

// Publisher puts messages in a queue, one at a time, each confirmed by RabbitMQ. It may be used by several goroutines.
type Publisher struct {
	server Server
	queue  Queue
	turn   chan struct{} // held by the one that publishes, with the link
	link   *link
}

// Publisher makes one. It connects at its first message.
func (s Server) Publisher(queue Queue) *Publisher {
	return &Publisher{server: s, queue: queue, turn: make(chan struct{}, 1)}
}

// Publish puts a message in the queue: nil once RabbitMQ has it. ctx says how long that may take.
func (p *Publisher) Publish(ctx context.Context, message []byte) error {
	if err := ctx.Err(); err != nil { // a select picks any of what is ready: the message would leave one time in two
		return err
	}
	select {
	case p.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.turn }()

	before := p.link != nil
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

// Connect opens the connection before the first message, for a service that does not start without RabbitMQ.
func (p *Publisher) Connect(ctx context.Context) error {
	select {
	case p.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.turn }()

	if err := p.open(ctx); err != nil {
		return fmt.Errorf("rabbitmq: %s: %w", p.queue.Name, err)
	}
	return nil
}

// open connects, unless it is done.
func (p *Publisher) open(ctx context.Context) (err error) {
	if p.link != nil {
		return nil
	}
	p.link, err = p.server.connect(ctx, func(ch *amqp.Channel) error {
		if err := ch.Confirm(false); err != nil {
			return err
		}
		return declare(ch, p.queue)
	})
	return err
}

func (p *Publisher) publish(ctx context.Context, message []byte) error {
	if err := p.open(ctx); err != nil {
		return err
	}
	return p.link.during(ctx, func() error {
		confirmation, err := p.link.channel.PublishWithDeferredConfirm("", p.queue.Name, false, false, amqp.Publishing{Body: message})
		if err != nil {
			return err
		}
		taken, err := confirmation.WaitContext(ctx)
		if err == nil && !taken {
			err = errors.New("the message was not taken")
		}
		return err
	})
}

func (p *Publisher) drop() {
	go p.link.hangUp() // which nothing has to wait for
	p.link = nil
}

// Close closes the connection, once the message being published has its answer or has waited for it long enough.
func (p *Publisher) Close() {
	p.turn <- struct{}{}
	defer func() { <-p.turn }()
	p.link.hangUp()
	p.link = nil
}

// Broadcaster sends live prices to whoever follows them: none is confirmed, and one that nobody follows is dropped. It
// is one goroutine's.
type Broadcaster struct {
	server Server
	link   *link
}

// Broadcaster makes one. It connects at its first price.
func (s Server) Broadcaster() *Broadcaster { return &Broadcaster{server: s} }

// Send sends a price under its key, which RabbitMQ keeps for lasts at most. ctx says how long that may take: a server
// that reads no more stops whoever writes to it. After a failure, the next one connects again: when to try is the
// caller's.
func (b *Broadcaster) Send(ctx context.Context, key string, message []byte, lasts time.Duration) (err error) {
	if b.link == nil {
		if b.link, err = b.server.connect(ctx, declarePrices); err != nil {
			return err
		}
	}
	err = b.link.during(ctx, func() error {
		return b.link.channel.Publish(prices, key, false, false, amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Transient,
			Expiration:   fmt.Sprint(lasts.Milliseconds()),
			Body:         message,
		})
	})
	if err != nil {
		go b.link.hangUp()
		b.link = nil
	}
	return err
}

func declarePrices(ch *amqp.Channel) error {
	return ch.ExchangeDeclare(prices, amqp.ExchangeTopic, false, false, false, false, nil)
}

// Close closes the connection.
func (b *Broadcaster) Close() {
	b.link.hangUp()
	b.link = nil
}
