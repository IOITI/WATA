package rabbit

import (
	"context"
	"errors"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Kind is what kept RabbitMQ from taking a message, in a word: the name Python gives it, by which the services' lines
// say it.
func Kind(err error) string {
	var refused *amqp.Error
	switch {
	case errors.As(err, &refused) && refused.Code == amqp.AccessRefused:
		return "ProbableAuthenticationError"
	case errors.Is(err, context.DeadlineExceeded):
		return "TimeoutError"
	}
	return "AMQPConnectionError"
}
