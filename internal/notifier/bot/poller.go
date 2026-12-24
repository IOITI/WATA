package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/telegram"
)

const (
	// Telegram holds a getUpdates this long while nothing comes; the request waits a little longer.
	pollFor     = 50 * time.Second
	pollWithin  = pollFor + 10*time.Second
	sendWithin  = 10 * time.Second
	wrongBot    = 10 * time.Minute // waited when Telegram refuses the bot itself
	saidAgain   = 10 * time.Minute
	oldestAsked = 120 // seconds
	perMinute   = 6
	// Telegram takes 4,096 characters a message.
	longestAnswer = 4000
)

// failureWaits are those after a failure, then after another, the last one again after them.
var failureWaits = []time.Duration{5 * time.Second, 15 * time.Second, time.Minute}

const longestWait = time.Minute

// Poller reads the bot's updates, one getUpdates after the other, and answers the commands among them.
//
// Only the chat the bot writes to is answered. A message of any other is passed over without a word, which would tell a
// stranger that the bot listens. Each command is answered once, in one message: one older than two minutes, sent while
// the service was stopped and given again after its start, is not, nor are those over six a minute. Only getUpdates and
// sendMessage are asked of Telegram: never a webhook, never the bot's settings.
type Poller struct {
	// Ask calls a method of the Bot API: a telegram.Bot's.
	Ask func(ctx context.Context, method string, arguments *pyjson.Object, within time.Duration) (telegram.Answer, error)
	// Answer is what is said to a command: a Commands'.
	Answer func(ctx context.Context, command string) string
	Chat   string
	Log    *slog.Logger

	offset     int64 // the first update that was not read; 0 before the first one
	failures   int   // in a row
	answered   []time.Time
	toldToWait bool
	lastSaid   map[string]time.Time
}

// Run reads until ctx ends. What was asked and not answered then is given again after the next start.
func (p *Poller) Run(ctx context.Context) {
	p.Log.Info("Reading the bot's commands (reporting.telegram_commands)")
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(p.guarded(ctx)):
		}
	}
}

// guarded polls once. The messages of the queue are sent by the same process: they go on, whatever becomes of a command.
func (p *Poller) guarded(ctx context.Context) (wait time.Duration) {
	wait = longestWait
	fault.Guard(p.Log, "The bot's commands failed", func() { wait = p.poll(ctx) })
	return wait
}

// poll asks for the updates once, and answers the commands they bring. It gives how long to wait before the next time.
func (p *Poller) poll(ctx context.Context) time.Duration {
	arguments := pyjson.Obj("timeout", int(pollFor.Seconds()), "allowed_updates", []any{"message"})
	if p.offset != 0 {
		arguments.Set("offset", p.offset)
	}
	answer, reached := p.ask(ctx, "getUpdates", arguments, pollWithin)
	switch {
	case ctx.Err() != nil:
		return 0
	case !reached:
		return p.failed()
	case answer.Status != 200 || !pyjson.Truthy(answer.Body.Get("ok")):
		return p.refused(answer)
	}
	p.failures = 0
	updates := answer.Body.List("result")
	for _, one := range updates {
		update, _ := one.(*pyjson.Object)
		id, is := pyjson.Whole(update.Get("update_id"))
		if !is {
			continue
		}
		// Past it whatever becomes of it: Telegram gives it again until the offset says that it was read.
		p.offset = id + 1
		if message, is := update.Get("message").(*pyjson.Object); is {
			p.read(ctx, message)
		}
		if ctx.Err() != nil {
			return 0
		}
	}
	return 0
}

// ask calls the Bot API, and says when it could not be reached.
func (p *Poller) ask(ctx context.Context, method string, arguments *pyjson.Object, within time.Duration) (answer telegram.Answer, reached bool) {
	answer, err := p.Ask(ctx, method, arguments, within)
	if err != nil && ctx.Err() == nil {
		why, unreachable := err.Error(), (*telegram.Unreachable)(nil)
		if errors.As(err, &unreachable) {
			why = unreachable.Kind
		}
		p.sayOnceInAWhile("unreachable", "Telegram could not be reached for the commands: "+why)
	}
	return answer, err == nil
}

// refused says why getUpdates was refused, and gives how long to wait.
func (p *Poller) refused(answer telegram.Answer) time.Duration {
	switch answer.Status {
	case 409:
		p.sayOnceInAWhile("conflict", fmt.Sprintf("The bot's commands are not read: %s. Another program reads this bot's updates, "+
			"or it has a webhook", answer.Description()))
		return longestWait
	case 401, 403, 404:
		p.sayOnceInAWhile("wrong_bot", fmt.Sprintf("Telegram refuses the bot (%d): no command is read", answer.Status))
		return wrongBot
	case 429:
		parameters, _ := answer.Body.Get("parameters").(*pyjson.Object)
		if seconds, is := pyjson.Real(parameters.Get("retry_after")); is && seconds > 0 {
			return time.Duration(seconds * float64(time.Second))
		}
	}
	p.sayOnceInAWhile("refused", fmt.Sprintf("Telegram refused getUpdates (%d): %s", answer.Status, answer.Description()))
	return p.failed()
}

func (p *Poller) failed() time.Duration {
	wait := failureWaits[min(p.failures, len(failureWaits)-1)]
	p.failures++
	return wait
}

// read answers a message, if it is a command of the bot's own chat.
func (p *Poller) read(ctx context.Context, message *pyjson.Object) {
	chat, _ := message.Get("chat").(*pyjson.Object)
	if pytext.Str(chat.Get("id")) != p.Chat {
		p.sayOnceInAWhile("stranger", "A message to the bot from another chat was passed over")
		return
	}
	text, _ := message.Get("text").(string)
	command := commandOf(text)
	if command == "" {
		return
	}
	now := time.Now()
	if sent, is := pyjson.Real(message.Get("date")); is {
		if age := pytime.Timestamp(now) - sent; age > oldestAsked {
			p.Log.Info(fmt.Sprintf("A command of %d s ago was not answered: %s", int64(age), pytext.Head(command, 40)))
			return
		}
	}
	for len(p.answered) > 0 && now.Sub(p.answered[0]) >= time.Minute {
		p.answered = p.answered[1:]
	}
	if len(p.answered) >= perMinute {
		if !p.toldToWait {
			p.toldToWait = true
			left := time.Minute - now.Sub(p.answered[0])
			p.send(ctx, fmt.Sprintf("Too many commands: the next ones are answered again in %d s.", max(1, int(left/time.Second))))
		}
		return
	}
	p.answered, p.toldToWait = append(p.answered, now), false
	p.Log.Info("Answering the command " + pytext.Head(command, 40))
	p.send(ctx, p.Answer(ctx, command))
}

func (p *Poller) send(ctx context.Context, text string) {
	if pytext.Len(text) > longestAnswer {
		text = pytext.Head(text, longestAnswer-1) + "…"
	}
	answer, reached := p.ask(ctx, "sendMessage", pyjson.Obj("chat_id", p.Chat, "text", text), sendWithin)
	switch {
	case ctx.Err() != nil:
	case !reached:
		p.sayOnceInAWhile("send", "Telegram did not take a command's answer (None): ")
	case answer.Status != 200:
		p.sayOnceInAWhile("send", fmt.Sprintf("Telegram did not take a command's answer (%d): %s", answer.Status, answer.Description()))
	}
}

// sayOnceInAWhile says a line of a kind once every ten minutes: a failure repeated is not repeated in the log.
func (p *Poller) sayOnceInAWhile(kind, line string) {
	last, said := p.lastSaid[kind]
	if said && time.Since(last) < saidAgain {
		return
	}
	if p.lastSaid == nil {
		p.lastSaid = map[string]time.Time{}
	}
	p.lastSaid[kind] = time.Now()
	p.Log.Warn(line)
}
