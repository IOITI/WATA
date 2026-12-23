// Package bot is what WATA's bot answers when the operator asks it (reporting.telegram_commands, off unless true):
// /status, /positions, /day, /signals and /help.
//
// It only reads. Each command looks once at the database, on a connection that PostgreSQL keeps from writing, and at the
// calendars of package market. Nothing here pauses, resumes, closes, restarts, saves a setting or switches a rule, and
// nothing is put in a queue: a test holds what this package may import. An answer names no account key, token, chat or
// id: the reasons the services wrote are cleaned as a line of the logs is, and long numbers are taken out.
package bot

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const help = "WATA answers these commands, and only reads: nothing here pauses, resumes, closes, restarts or changes anything.\n" +
	"/status: services, pause, Saxo login, prices, positions, today, next US release\n" +
	"/positions: open positions and their live value\n" +
	"/day: today's trades\n" +
	"/signals: the last 5 signals and what became of them\n" +
	"/help: this list"

const (
	// answerWithin is how long a command may take in all, whatever the database does.
	answerWithin = 15 * time.Second
	lastSignals  = 5
)

// Glance is what a command reads of the database: a postgres.Glance.
type Glance interface {
	Services() []postgres.SeenService
	Pause() postgres.SeenPause
	SaxoLogin(environment string) *postgres.SeenLogin
	CapitalFeed() *postgres.SeenState
	Recording() *postgres.SeenRecording
	Engine() *postgres.SeenState
	OpenPositions() []postgres.SeenPosition
	Worst(positionIDs []string) map[string]float64
	ClosedBetween(from, until time.Time) []postgres.SeenTrade
	OpenedBetween(from, until time.Time) int
	LastSignals(count int) []postgres.SeenSignal
	Err() error
	Close()
}

// Commands answers the bot's commands, each from the database as it is when it is asked.
type Commands struct {
	settings
	// look opens the database for one command.
	look func(context.Context) (Glance, error)
	// redact takes the secrets out of a text.
	redact func(string) string
}

// settings are what the answers need of the configuration.
type settings struct {
	zoneName                      string
	zone                          *time.Location // the trading timezone
	saxo                          string         // which of Saxo's environments
	capitalFeed, recorder, engine bool           // those that are switched on
	news                          *market.NewsRule
	most                          int64 // positions opened a day; any number unless it is above 0
}

// New makes them from the configuration, read once at the service's start.
func New(c *config.Config, look func(context.Context) (Glance, error), redact func(string) string) (*Commands, error) {
	s, err := settingsOf(c)
	if err != nil {
		return nil, err
	}
	return &Commands{s, look, redact}, nil
}

func settingsOf(c *config.Config) (settings, error) {
	s := settings{
		zoneName:    cmp.Or(c.Text("trade.config.general.timezone", ""), "Europe/Paris"),
		saxo:        cmp.Or(c.Text("saxo_auth.env", ""), "live"),
		capitalFeed: c.On("trade.config.capital_feed.enabled", false),
		recorder:    c.On("trade.config.price_recorder.enabled", false),
		engine:      c.On("trade.config.ta_engine.enabled", false),
	}
	var err error
	if s.zone, err = pytime.Zone(s.zoneName); err != nil {
		return s, err
	}
	if rule := c.Rule("macro_news"); rule != nil {
		news, err := market.NewsRuleFrom(rule)
		if err != nil {
			return s, err
		}
		s.news = &news
	}
	s.most, _ = pyjson.Whole(c.Rule("risk_management").Get("max_trades_per_day"))
	return s, nil
}

// commandOf is the command a message is, in lower case and without the bot's name (/status@wata_bot); "" for a plain
// text.
func commandOf(text string) string {
	words := pytext.Fields(text)
	if len(words) == 0 || !strings.HasPrefix(words[0], "/") {
		return ""
	}
	command, _, _ := strings.Cut(words[0], "@")
	return strings.ToLower(command)
}

// Answer is the answer to a command, in one message. A failure is one too, and says its kind alone.
func (c *Commands) Answer(ctx context.Context, command string) string {
	var say func(Glance, clock) string
	switch command {
	case "/help", "/start": // /start is what Telegram sends when the chat is first opened
		return help
	case "/status":
		say = c.status
	case "/positions":
		say = c.positions
	case "/day":
		say = c.day
	case "/signals":
		say = c.signals
	default:
		return "Unknown command " + c.cleaned(command, 40) + ".\n\n" + help
	}
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	glance, err := c.look(ctx)
	if err != nil {
		return unread(err)
	}
	defer glance.Close()
	said := say(glance, clock{pytime.Now().In(c.zone), c.zoneName})
	if err := glance.Err(); err != nil {
		return unread(err)
	}
	return said
}

func unread(err error) string {
	kind := postgres.Kind(err)
	if strings.ContainsFunc(kind, unicode.IsSpace) { // the server's own words, which may name what it holds
		kind = "PostgresError"
	}
	return "Could not read WATA's database (" + kind + "): nothing was answered."
}

func (c *Commands) status(g Glance, at clock) string {
	var trader, monitor *postgres.SeenService
	for _, one := range g.Services() {
		switch one.Service {
		case "trader":
			trader = &one
		case "position_monitor":
			monitor = &one
		}
	}
	lines := []string{
		fmt.Sprintf("WATA at %s (%s)", at.say(&at.now), at.zone),
		traderLine(trader, at),
		monitorLine(monitor, at),
		pauseLine(g.Pause(), at),
		saxoLine(g.SaxoLogin(c.saxo), at),
	}
	if c.capitalFeed {
		lines = append(lines, stateLine("Capital.com feed", g.CapitalFeed(), feedSilentAfter, at))
	}
	if c.recorder {
		var last *postgres.SeenState
		if recording := g.Recording(); recording != nil {
			last = &postgres.SeenState{At: recording.At, State: "recording " + count(recording.Bars, "instrument")}
		}
		lines = append(lines, stateLine("Price recorder", last, recorderSilentAfter, at))
	}
	if c.engine {
		lines = append(lines, stateLine("TA engine", g.Engine(), engineSilentAfter, at))
	}
	lines = append(lines, positionsLine(g.OpenPositions()), todayLine(g.ClosedBetween(at.today())))
	if line := marketLine(market.Days(), at); line != "" {
		lines = append(lines, line)
	}
	return strings.Join(append(lines, releaseLine(market.News(), c.news, at)), "\n")
}

func (c *Commands) positions(g Glance, at clock) string {
	open := g.OpenPositions()
	if len(open) == 0 {
		return fmt.Sprintf("No open position at %s (%s)", at.say(&at.now), at.zone)
	}
	ids := make([]string, len(open))
	for i, position := range open {
		ids[i] = position.ID
	}
	worst := g.Worst(ids)
	blocks := []string{fmt.Sprintf("%s at %s (%s)", count(len(open), "open position"), at.say(&at.now), at.zone)}
	for _, position := range open {
		var lowest *float64
		if percent, known := worst[position.ID]; known {
			lowest = &percent
		}
		blocks = append(blocks, c.positionLines(position, lowest, at))
	}
	return strings.Join(blocks, "\n\n")
}

func (c *Commands) day(g Glance, at clock) string {
	from, until := at.today()
	closed := g.ClosedBetween(from, until)
	opened := fmt.Sprintf("Positions opened today: %d", g.OpenedBetween(from, until))
	if c.most > 0 {
		opened += fmt.Sprintf(" of %d a day at most", c.most)
	}
	lines := []string{fmt.Sprintf("Today, %s (%s)", at.now.Format("Mon 2 Jan"), at.zone), todayLine(closed)}
	for _, trade := range closed {
		lines = append(lines, c.tradeLine(trade, at))
	}
	for _, position := range g.OpenPositions() {
		lines = append(lines, fmt.Sprintf("Open: %s since %s, live %s",
			side(position.Direction), at.say(position.OpenedAt), percent(position.Performance)))
	}
	return strings.Join(append(lines, opened), "\n")
}

func (c *Commands) signals(g Glance, at clock) string {
	last := g.LastSignals(lastSignals)
	if len(last) == 0 {
		return "No signal in the journal"
	}
	lines := []string{fmt.Sprintf("Last %s (%s)", count(len(last), "signal"), at.zone)}
	for _, signal := range last {
		lines = append(lines, c.signalLine(signal, at))
	}
	return strings.Join(lines, "\n")
}
