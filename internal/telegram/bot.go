// Package telegram is Telegram's Bot API as WATA uses it, and the way a service's messages take to it: the queue that
// the telegram service empties, or Telegram itself when RabbitMQ does not take one.
//
// The address of the Bot API holds the bot's token, and Go's errors name the address they are about. None of them
// leaves this package: a failure is told by its kind alone.
package telegram

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// API is where Telegram's Bot API is.
const API = "https://api.telegram.org"

// StandIn is the variable that leads a program to a stand-in for Telegram: the tests from outside. Only an address of
// this machine is taken, any other being given the bot's token and WATA's messages.
const StandIn = "WATA_TELEGRAM_API"

// Bot is a bot of Telegram's, and the chat it writes to.
type Bot struct {
	Token string
	Chat  any    // a number or a text, as the configuration holds it
	API   string // where the Bot API is; API when empty
}

// FromConfig is the bot the configuration names, over which its credential is laid. false while its token or its chat
// is missing.
func FromConfig(c *config.Config) (Bot, bool) {
	token, chat := c.Value("telegram.bot_token"), c.Value("telegram.chat_id")
	if !pyjson.Truthy(token) || !pyjson.Truthy(chat) {
		return Bot{}, false
	}
	return BotOf(pytext.Str(token), chat), true
}

// BotOf is a bot by its token, and the chat it writes to.
func BotOf(token string, chat any) Bot {
	bot := Bot{Token: token, Chat: chat}
	if given := os.Getenv(StandIn); here(given) {
		bot.API = given
	}
	return bot
}

// here says whether an address is one of this machine.
func here(address string) bool {
	at, err := url.Parse(address)
	if err != nil {
		return false
	}
	host, err := netip.ParseAddr(at.Hostname())
	return err == nil && host.IsLoopback()
}

// String is what is written of a Bot wherever one is: nothing of its token.
func (b Bot) String() string { return "Telegram's bot" }

// Answer is what Telegram answered, a refusal included.
type Answer struct {
	Status int
	Body   *pyjson.Object // nil when it is no JSON object
}

// Taken says whether Telegram did what it was asked.
func (a Answer) Taken() bool { return a.Status >= 200 && a.Status < 300 }

// Description is what Telegram says of a refusal, its first 200 characters.
func (a Answer) Description() string {
	said := a.Body.Get("description")
	if !pyjson.Truthy(said) {
		return ""
	}
	return pytext.Head(pytext.Str(said), 200)
}

// Unreachable is a request that had no answer. It has the failure's name in the two libraries of the Python, which the
// lines of the logs say: requests for the telegram service, httpx for a service that writes to Telegram itself.
type Unreachable struct{ Requests, HTTPX string }

func (e *Unreachable) Error() string { return "Telegram could not be reached: " + e.Requests }

// Write sends a text to the bot's chat.
func (b Bot) Write(ctx context.Context, text any, within time.Duration) (Answer, error) {
	return b.Ask(ctx, "sendMessage", pyjson.Obj("chat_id", b.Chat, "text", text), within)
}

// Ask calls a method of the Bot API. within is how long it may take to connect, then how long Telegram may take to
// answer. The error is an Unreachable, or ctx's own once ctx has ended.
func (b Bot) Ask(ctx context.Context, method string, arguments *pyjson.Object, within time.Duration) (Answer, error) {
	body, err := pyjson.Marshal(arguments, pyjson.Style{})
	if err != nil {
		return Answer{}, err
	}
	var connected atomic.Bool
	asking, cancel := context.WithCancel(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	}))
	defer cancel()
	request, err := http.NewRequestWithContext(asking, http.MethodPost, cmp.Or(b.API, API)+"/bot"+b.Token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return Answer{}, &Unreachable{"InvalidURL", "InvalidURL"}
	}
	request.Header.Set("Content-Type", "application/json")
	// A connection for each request: one kept open may be closed by Telegram just as a message leaves on it, and nobody
	// knows then whether it was taken.
	client := http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: within}).DialContext,
			TLSHandshakeTimeout:   within,
			ResponseHeaderTimeout: within,
			DisableKeepAlives:     true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return Answer{}, cmp.Or(ctx.Err(), error(unreachable(err, connected.Load())))
	}
	defer response.Body.Close()
	late := time.AfterFunc(within, cancel)
	text, err := io.ReadAll(response.Body)
	if !late.Stop() && err != nil {
		err = context.DeadlineExceeded
	}
	if err != nil {
		return Answer{}, cmp.Or(ctx.Err(), error(cutShort(err)))
	}
	answer := Answer{Status: response.StatusCode}
	if value, err := pyjson.Unmarshal(text); err == nil {
		answer.Body, _ = value.(*pyjson.Object)
	}
	return answer, nil
}

// unreachable names what kept an answer from coming. What fails between the dialling and the connection is TLS.
func unreachable(err error, connected bool) *Unreachable {
	var dialling *net.OpError
	late := timedOut(err)
	switch step := errors.As(err, &dialling) && dialling.Op == "dial"; {
	case step && late:
		return &Unreachable{"ConnectTimeout", "ConnectTimeout"}
	case step:
		return &Unreachable{"ConnectionError", "ConnectError"}
	case !connected && late:
		return &Unreachable{"ReadTimeout", "ConnectTimeout"}
	case !connected:
		return &Unreachable{"SSLError", "ConnectError"}
	case late:
		return &Unreachable{"ReadTimeout", "ReadTimeout"}
	case errors.Is(err, syscall.ECONNRESET):
		return &Unreachable{"ConnectionError", "ReadError"}
	}
	return &Unreachable{"ConnectionError", "RemoteProtocolError"}
}

// cutShort names what kept the rest of an answer from coming.
func cutShort(err error) *Unreachable {
	switch {
	case timedOut(err):
		return &Unreachable{"ConnectionError", "ReadTimeout"}
	case errors.Is(err, syscall.ECONNRESET):
		return &Unreachable{"ChunkedEncodingError", "ReadError"}
	}
	return &Unreachable{"ChunkedEncodingError", "RemoteProtocolError"}
}

func timedOut(err error) bool {
	var late net.Error
	return errors.As(err, &late) && late.Timeout()
}
