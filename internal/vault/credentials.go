package vault

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The names of the credentials.
const (
	TelegramBot       = "telegram.bot"
	WebhookToken      = "webhook.token"
	InternalToken     = "internal.token"
	CapitalLogin      = "capital.login"
	HeartbeatURL      = "heartbeat.url"
	AnthropicAPI      = "anthropic.api"
	LuxAlgoOAuth      = "luxalgo.oauth"
	SaxoLiveApp       = "saxo.live.app"
	SaxoSimulationApp = "saxo.simulation.app"
)

// Part is one of the values a credential is made of.
type Part struct {
	Key, Label string
	Secret     bool
	Expected   string // what is said to be expected when a value is refused
	Most       int    // how many characters at most
	pattern    *regexp.Regexp
}

// Credential is one of those WATA keeps sealed in PostgreSQL. Never there: the database's own password, RabbitMQ's, the
// keys, the control service's token. What the database needs to be reached cannot be kept in it.
type Credential struct {
	Name, Label string
	Readers     []string // the only services it is sealed for
	Parts       []Part
	Overlay     map[string]string // where its parts are laid over the configuration in memory, for what reads them there
	Fingerprint string            // the secret part whose last four characters are shown
	Generated   bool              // made by WATA, never typed: rotated, the value before kept for a while
	SignedIn    bool              // obtained by signing in from its page, never typed
	OldPlace    string            // where it was kept before PostgreSQL
}

func part(key, label string, secret bool, pattern, expected string) Part {
	return Part{Key: key, Label: label, Secret: secret, Expected: expected, Most: 256, pattern: regexp.MustCompile(pattern)}
}

func (p Part) most(characters int) Part {
	p.Most = characters
	return p
}

// saxoReaders are the services that log in to Saxo: its apps and its tokens are sealed for them.
var saxoReaders = []string{"trader", "position_monitor", "watchlist_manager", "price_recorder"}

func token() Part {
	return part("token", "Token", true, `^[A-Za-z0-9_-]{24,128}$`, "24 to 128 letters, digits, - and _")
}

func saxoApp(environment string) Credential {
	return Credential{
		Name: "saxo." + environment + ".app", Label: "Saxo " + environment + " app", Readers: saxoReaders,
		Parts: []Part{
			part("app_key", "App key", false, `^[A-Za-z0-9]{16,64}$`,
				"the app's key, as Saxo's developer portal shows it: letters and digits"),
			part("app_secret", "App secret", true, `^[A-Za-z0-9]{16,64}$`,
				"the app's secret, as Saxo's developer portal shows it: letters and digits"),
		},
		Fingerprint: "app_secret",
		OldPlace:    "config.json (authentication.saxo.app_config_object), for the environment saxo_auth.env names",
	}
}

const visible = `[^\s\v\x1c-\x1f\x85\p{Z}]` // Python's \S

// Catalog is every credential there is.
var Catalog = []Credential{
	{
		Name: TelegramBot, Label: "Telegram bot",
		// The services that send Telegram messages themselves when RabbitMQ does not take them.
		Readers: []string{"telegram", "trader", "position_monitor", "price_recorder", "capital_feed", "ta_engine", "admin"},
		Parts: []Part{
			part("token", "Bot token", true, `^\p{Nd}{5,15}:[A-Za-z0-9_-]{30,64}$`,
				"as BotFather gives it: the bot's number, a colon, then about 35 letters, digits, - and _"),
			part("chat_id", "Chat id", false, `^(-?\p{Nd}{1,20}|@[A-Za-z0-9_]{5,32})$`,
				"a number (negative for a group), or @ and a channel's name"),
		},
		Overlay:     map[string]string{"token": "telegram.bot_token", "chat_id": "telegram.chat_id"},
		Fingerprint: "token",
		OldPlace:    "config.json (telegram.bot_token, telegram.chat_id)",
	},
	{
		Name: WebhookToken, Label: "TradingView webhook token", Readers: []string{"web_server", "admin"},
		Parts: []Part{token()}, Fingerprint: "token", Generated: true,
		OldPlace: "var/lib/web_server (the token file, encrypted with webserver.app_secret)",
	},
	{
		Name: InternalToken, Label: "Internal token", Readers: []string{"web_server", "trader", "scheduler", "ta_engine", "admin"},
		Parts: []Part{token()}, Fingerprint: "token", Generated: true,
		OldPlace: "var/lib/web_server (the TradingView webhook's token, which it was until v0.43.0)",
	},
	{
		Name: CapitalLogin, Label: "Capital.com login", Readers: []string{"capital_feed"},
		Parts: []Part{
			part("api_key", "API key", true, `^`+visible+`{8,128}$`, "the key as Capital.com shows it once, without spaces"),
			part("identifier", "Login", false, `^`+visible+`{3,254}$`,
				"the email (or login) of the account, without spaces").most(254),
			part("password", "Key's password", true, `^.{1,128}\n?$`, "the password chosen for the key, not the account's"),
		},
		Fingerprint: "api_key",
		OldPlace:    ".env (CAPITAL_API_KEY, CAPITAL_IDENTIFIER, CAPITAL_PASSWORD)",
	},
	{
		Name: HeartbeatURL, Label: "Outside watcher", Readers: []string{"position_monitor"},
		Parts: []Part{
			part("url", "Ping address", true, `^https://[^\s\v\x1c-\x1f\x85\p{Z}/?#]+/`+visible+`*$`,
				"an https:// address, as the watcher (healthchecks.io...) gives it").most(2048),
		},
		Fingerprint: "url",
		OldPlace:    ".env (WATA_HEARTBEAT_URL)",
	},
	{
		Name: AnthropicAPI, Label: "Claude API key", Readers: []string{"admin"}, // whose AI agent alone calls it
		Parts: []Part{
			part("key", "API key", true, `^sk-ant-[A-Za-z0-9_-]{16,200}$`,
				"the key as Anthropic's Console gives it once: sk-ant- then letters, digits, - and _"),
		},
		Fingerprint: "key",
	},
	{
		Name: LuxAlgoOAuth, Label: "LuxAlgo account", Readers: []string{"admin"}, // which alone calls LuxAlgo's tools
		Parts: []Part{
			part("client_id", "Client id", false, `^[A-Za-z0-9._~-]{4,256}$`, "the client LuxAlgo registered for the admin"),
			part("redirect_uri", "Return address", false, `^https?://[^\s\v\x1c-\x1f\x85\p{Z}/?#]+/api/luxalgo/callback$`,
				"the admin's own address, ending /api/luxalgo/callback").most(512),
			part("access_token", "Access token", true, `^[A-Za-z0-9._~+/=-]{8,}$`, "as LuxAlgo gives it").most(4096),
			part("refresh_token", "Refresh token", true, `^[A-Za-z0-9._~+/=-]{8,}$`, "as LuxAlgo gives it").most(4096),
			part("expires_at", "Expires", false, `^\p{Nd}{9,12}$`, "when the access token lapses, in seconds since 1970"),
			part("account", "Account", false, `^.{1,254}$`, "the account signed in").most(254),
		},
		Fingerprint: "refresh_token",
		SignedIn:    true,
	},
	saxoApp("live"),
	saxoApp("simulation"),
}

// Named is the credential of a name.
func Named(name string) (Credential, bool) {
	at := slices.IndexFunc(Catalog, func(c Credential) bool { return c.Name == name })
	if at < 0 {
		return Credential{}, false
	}
	return Catalog[at], true
}

// OfRole are the credentials a service reads.
func OfRole(role string) []Credential {
	return slices.DeleteFunc(slices.Clone(Catalog), func(c Credential) bool { return !slices.Contains(c.Readers, role) })
}

// Check gives a value as it will be sealed: each part present and as expected, nothing else. Its refusal says which
// part and what is expected, never the value.
func Check(name string, given any) (*pyjson.Object, error) {
	credential, known := Named(name)
	if !known {
		return nil, fmt.Errorf("%s is not one of WATA's credentials", name)
	}
	parts, is := given.(*pyjson.Object)
	if !is {
		return nil, fmt.Errorf("%s: its parts are expected as an object", credential.Label)
	}
	var unknown []string
	for key := range parts.Keys() {
		if !slices.ContainsFunc(credential.Parts, func(p Part) bool { return p.Key == key }) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("%s has no %s", credential.Label, strings.Join(unknown, ", "))
	}
	value := &pyjson.Object{}
	for _, p := range credential.Parts {
		text, is := parts.Get(p.Key).(string)
		if n, whole := pyjson.Whole(parts.Get(p.Key)); whole {
			text, is = pytext.Str(n), true
		}
		stripped := pytext.Strip(text)
		if !is || stripped == "" {
			return nil, fmt.Errorf("%s: %s is missing", credential.Label, strings.ToLower(p.Label))
		}
		if p.Key != "password" {
			text = stripped
		}
		if pytext.Len(text) > p.Most || !p.pattern.MatchString(text) {
			return nil, fmt.Errorf("%s: %s is not as expected (%s)", credential.Label, strings.ToLower(p.Label), p.Expected)
		}
		value.Set(p.Key, text)
	}
	return value, nil
}

// Fingerprint is the last four characters of a credential's secret part: enough to tell two values apart, never to use
// one. "" when it has none.
func Fingerprint(name string, value *pyjson.Object) string {
	credential, _ := Named(name)
	secret, _ := value.Get(credential.Fingerprint).(string)
	if pytext.Len(secret) < 12 {
		return ""
	}
	return pytext.Tail(secret, 4)
}

// PublicOf is what of a value is shown: its public parts, and the host of an address, never its path, the secret.
func PublicOf(name string, value *pyjson.Object) *pyjson.Object {
	credential, _ := Named(name)
	public := &pyjson.Object{}
	for _, p := range credential.Parts {
		if !p.Secret && value.Has(p.Key) {
			public.Set(p.Key, value.Get(p.Key))
		}
	}
	if text, is := value.Get("url").(string); is && name == HeartbeatURL {
		var host any
		if address, err := url.Parse(text); err == nil && address.Hostname() != "" {
			host = strings.ToLower(address.Hostname())
		}
		public.Set("host", host)
	}
	return public
}

// graces are how long the token before a rotation is still accepted: TradingView's alerts are changed by hand, one by
// one, and the services that send the internal token are restarted in a few minutes.
var graces = map[string]time.Duration{WebhookToken: time.Hour, InternalToken: 15 * time.Minute}

// Accepted are the tokens the web server takes at a moment: the current one, and the one before for a while after a
// rotation.
func Accepted(name string, value *pyjson.Object, now time.Time) []string {
	current, _ := value.Get("token").(string)
	if current == "" {
		return nil
	}
	tokens := []string{current}
	previous, _ := value.Get("previous").(string)
	rotated, _ := value.Get("rotated_at").(string)
	if previous != "" && rotated != "" {
		at, aware, err := pytime.Parse(rotated)
		if since := now.Sub(at); err == nil && aware && since >= 0 && since < graces[name] {
			tokens = append(tokens, previous)
		}
	}
	return tokens
}
