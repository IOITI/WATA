package rabbit

import (
	"context"
	"errors"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/IOITI/wata/internal/fault"
)

// Consume hands the messages of a queue to handle, one at a time, until ctx ends. A message leaves the queue once handle
// has returned nil. One it returns an error for goes back first in the queue and is given again at once, so handle takes
// its time before it says so; one whose handling was cut off is given again too. A connection that is lost, or is not
// there yet, is opened again.
func (s Server) Consume(ctx context.Context, queue Queue, handle func(message []byte) error) {
	s.keep(ctx, queue.Name, func(ch *amqp.Channel) (<-chan amqp.Delivery, error) {
		if err := ch.Qos(1, 0, false); err != nil {
			return nil, err
		}
		if err := declare(ch, queue); err != nil {
			return nil, err
		}
		return ch.Consume(queue.Name, "", false, false, false, false, nil)
	}, func(message amqp.Delivery) error {
		if handle(message.Body) != nil {
			return message.Nack(false, true)
		}
		return message.Ack(false)
	})
}

// Listen hands the live prices sent under a key ("#" for all) to take, until ctx ends, through a queue of its own which
// goes with the connection. It holds longest messages at most, the oldest going first: a price is worth only its
// moment. Nothing is acknowledged.
func (s Server) Listen(ctx context.Context, key string, longest int, take func(message []byte)) {
	s.keep(ctx, prices+" "+key, priceQueue(key, longest), s.taking(take))
}

// Follow is Listen for one who says itself how it goes, and logs nothing of its own: reading is called each time the queue
// is read, failed each time it could not be, and the next try comes after the wait given.
func (s Server) Follow(ctx context.Context, key string, longest int, wait time.Duration, take func(message []byte), reading func(), failed func(error)) {
	for {
		err := s.read(ctx, priceQueue(key, longest), s.taking(take), reading)
		if ctx.Err() != nil {
			return
		}
		failed(err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func priceQueue(key string, longest int) func(*amqp.Channel) (<-chan amqp.Delivery, error) {
	return func(ch *amqp.Channel) (<-chan amqp.Delivery, error) {
		if err := declarePrices(ch); err != nil {
			return nil, err
		}
		queue, err := ch.QueueDeclare("", false, true, true, false, amqp.Table{
			amqp.QueueMaxLenArg: longest, amqp.QueueOverflowArg: "drop-head",
		})
		if err != nil {
			return nil, err
		}
		if err := ch.QueueBind(queue.Name, key, prices, false, nil); err != nil {
			return nil, err
		}
		return ch.Consume(queue.Name, "", true, false, false, false, nil)
	}
}

func (s Server) taking(take func(message []byte)) func(amqp.Delivery) error {
	return func(message amqp.Delivery) error {
		fault.Guard(s.Log, "A live price could not be taken", func() { take(message.Body) })
		return nil
	}
}

// The waits between two tries of a connection, the last one again after them.
var waits = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}

var errLost = errors.New("the connection was lost")

// keep reads what open starts and hands each message to handle, connecting again until ctx ends.
func (s Server) keep(ctx context.Context, what string, open func(*amqp.Channel) (<-chan amqp.Delivery, error), handle func(amqp.Delivery) error) {
	failures := 0
	for {
		err := s.read(ctx, open, handle, func() {
			if failures > 0 {
				s.Log.Info(fmt.Sprintf("RabbitMQ is read again: %s.", what))
			}
			failures = 0
		})
		if ctx.Err() != nil {
			return
		}
		wait := waits[min(failures, len(waits)-1)]
		if failures++; failures == 1 {
			s.Log.Warn(fmt.Sprintf("RabbitMQ cannot be read, %s (%v): trying again until it can.", what, err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (s Server) read(ctx context.Context, open func(*amqp.Channel) (<-chan amqp.Delivery, error), handle func(amqp.Delivery) error, reading func()) error {
	var messages <-chan amqp.Delivery
	l, err := s.connect(ctx, func(ch *amqp.Channel) (err error) {
		messages, err = open(ch)
		return err
	})
	if err != nil {
		return err
	}
	defer l.hangUp()
	reading()
	for ctx.Err() == nil { // asked by itself: of a select whose cases are all ready, one is taken at random
		select {
		case <-ctx.Done():
		case message, is := <-messages:
			if !is {
				return errLost
			}
			if err := handle(message); err != nil {
				return err
			}
		}
	}
	return nil
}
