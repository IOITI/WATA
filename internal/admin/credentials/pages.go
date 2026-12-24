package credentials

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
	"github.com/IOITI/wata/internal/web"
)

// tried is the message sent to see that the bot works.
const tried = "🧪 WATA Admin: this bot works. Restart the services that send through it to use it."

// Pages are those of the credentials. Every change is audited by its name and its last four characters, never its value.
type Pages struct {
	*Vault

	Desk *operator.Desk
	// TryKey asks the Claude API, with a key, for the model that the AI agent is set to use, which spends nothing.
	TryKey func(ctx context.Context, key string) (works bool, said string)
}

func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/credentials", p.list)
	doors.Editing.Put("/api/credentials/{name}", p.set)
	doors.Editing.Post("/api/credentials/{name}/rotate", p.rotate)
	doors.Editing.Delete("/api/credentials/{name}", p.remove)
	doors.Acting.Post("/api/credentials/webhook.token/show", p.showWebhook)
	doors.Acting.Post("/api/credentials/telegram.bot/test", p.tryTelegram)
	doors.SignedIn.Post("/api/credentials/anthropic.api/test", p.tryAnthropic)
}

func (p *Pages) list(r *http.Request, _ *struct{}) (any, error) { return p.Listed(r.Context()) }

type named struct {
	Name string `path:"name"`
}

func (p *Pages) set(r *http.Request, in *struct {
	named

	Body struct {
		Parts *pyjson.Object `json:"parts" values:"string" empty:""`
	} `body:"json"`
}) (any, error) {
	change, err := p.Set(r.Context(), in.Name, in.Body.Parts, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	p.record(r, "credential set", change)
	return pyjson.Obj("name", in.Name, "fingerprint", pyjson.TextOrNull(change.Fingerprint), "services", change.Services), nil
}

func (p *Pages) rotate(r *http.Request, in *named) (any, error) {
	change, err := p.Rotate(r.Context(), in.Name, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	p.record(r, "token rotated", change)
	return pyjson.Obj(
		"name", in.Name, "fingerprint", pyjson.TextOrNull(change.Fingerprint), "services", change.Services, "previous_accepted_seconds", change.Kept,
	), nil
}

func (p *Pages) remove(r *http.Request, in *named) (any, error) {
	if _, is := vault.Named(in.Name); !is {
		return nil, web.Refuse(http.StatusNotFound, in.Name+" is not one of WATA's credentials")
	}
	change, err := p.Remove(r.Context(), in.Name)
	if err != nil {
		return nil, err
	}
	p.record(r, "credential removed", change)
	return pyjson.Obj("name", in.Name, "services", change.Services), nil
}

func (p *Pages) record(r *http.Request, action string, change *Change) {
	said := change.Credential.Label
	if change.Fingerprint != "" {
		said += ", ending …" + change.Fingerprint
	}
	p.Desk.Record(r, action, fmt.Sprintf("%s; read by %s", said, strings.Join(change.Services, ", ")))
}

// open is one that must be set.
func (p *Pages) open(ctx context.Context, name, missing string) (*pyjson.Object, error) {
	value, err := p.Open(ctx, name)
	if err == nil && value.Len() == 0 {
		return nil, web.Refuse(http.StatusNotFound, missing)
	}
	return value, err
}

// showWebhook gives the address TradingView's alerts are sent to, its token included.
func (p *Pages) showWebhook(r *http.Request, _ *struct{}) (any, error) {
	value, err := p.open(r.Context(), vault.WebhookToken, "No TradingView webhook token is set")
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "webhook address shown", "")
	path := "/webhook?token=" + pytext.Str(value.Get("token"))
	var address any
	if domain := pytext.Strip(os.Getenv("WATA_API_DOMAIN")); domain != "" {
		address = "https://" + domain + path
	}
	return pyjson.Obj("token", value.Get("token"), "url", address, "path", path), nil
}

// tryTelegram sends a message with the bot as it is stored now, by the console itself: the bot works, whatever the telegram
// service still runs with.
func (p *Pages) tryTelegram(r *http.Request, _ *struct{}) (any, error) {
	value, err := p.open(r.Context(), vault.TelegramBot, "No Telegram bot is set")
	if err != nil {
		return nil, err
	}
	answer, err := telegram.BotOf(pytext.Str(value.Get("token")), value.Get("chat_id")).WriteDirectly(r.Context(), tried, 10*time.Second)
	works, said := err == nil && answer.Status == http.StatusOK, "Sent"
	if nobody := (*telegram.Unreachable)(nil); errors.As(err, &nobody) {
		said = "Telegram could not be reached (" + nobody.Kind + ")"
	} else if err != nil {
		return nil, err
	} else if !works {
		said = answer.Description()
		if said == "" {
			said = fmt.Sprint(answer.Status)
		}
		if answer.Body == nil {
			said = fmt.Sprintf("Answered %d", answer.Status)
		}
	}
	p.keepCheck(r.Context(), vault.TelegramBot, works, said)
	p.Desk.Record(r, "Telegram bot tried", said)
	return pyjson.Obj("ok", works, "detail", said), nil
}

func (p *Pages) tryAnthropic(r *http.Request, _ *struct{}) (any, error) {
	value, err := p.open(r.Context(), vault.AnthropicAPI, "No Claude API key is set")
	if err != nil {
		return nil, err
	}
	works, said := p.TryKey(r.Context(), pytext.Str(value.Get("key")))
	p.keepCheck(r.Context(), vault.AnthropicAPI, works, said)
	return pyjson.Obj("ok", works, "detail", said), nil
}

// keepCheck writes down what was seen of a credential. It says nothing of a database that does not take it.
func (p *Pages) keepCheck(ctx context.Context, name string, works bool, said string) {
	_ = p.Writer.RecordCheck(ctx, name, p.Reader.Role, works, said)
}
