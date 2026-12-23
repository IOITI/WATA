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
	"log/slog"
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
	// The database is opened for each command, and a command never waits long for it.
	connectWithin = 5 * time.Second
	readWithin    = 10 * time.Second // each read
	lastSignals   = 5
)

// reader is what the commands ask of the database: a postgres.DB, on a connection that cannot write.
type reader interface {
	Ping(ctx context.Context) error
	Heartbeats(ctx context.Context) (map[string]postgres.Heartbeat, error)
	ShownRiskState(ctx context.Context) (postgres.RiskState, error)
	SaxoLogin(ctx context.Context, environment string) (login postgres.SaxoLogin, there bool, err error)
	CapitalFeedSign(ctx context.Context) (postgres.Sign, error)
	RecorderSign(ctx context.Context) (at time.Time, bars int, err error)
	EngineSign(ctx context.Context) (postgres.Sign, error)
	ShownPositions(ctx context.Context) ([]postgres.ShownPosition, error)
	ClosuresBetween(ctx context.Context, from, until time.Time) ([]postgres.ShownClosure, error)
	OpenedBetween(ctx context.Context, from, until time.Time) (int, error)
	LastDecisions(ctx context.Context, most int) ([]postgres.Decision, error)
	Close()
}

// Commands answers the bot's commands, each from the database as it is when it is asked.
type Commands struct {
	settings
	open   func() (reader, error)
	redact func(string) string // takes the secrets out of a text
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

// New makes them from the configuration, read once at the service's start. redact takes the secrets out of a text.
func New(c *config.Config, log *slog.Logger, redact func(string) string) (*Commands, error) {
	s, err := settingsOf(c)
	if err != nil {
		return nil, err
	}
	open := func() (reader, error) {
		return postgres.Open(postgres.Address(c), postgres.Options{Max: 1, Settings: postgres.ReadOnly, Within: readWithin}, log)
	}
	return &Commands{s, open, redact}, nil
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
	var say saying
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
	ctx, cancel := context.WithTimeout(ctx, connectWithin+readWithin)
	defer cancel()
	said, err := c.read(ctx, say)
	if err != nil {
		kind := postgres.Kind(err)
		if strings.ContainsFunc(kind, unicode.IsSpace) { // the server's own words, which may name what it holds
			kind = "PostgresError"
		}
		return "Could not read WATA's database (" + kind + "): nothing was answered."
	}
	return said
}

// saying is a command's answer, out of the database. It fails at the first thing that cannot be read.
type saying func(ctx context.Context, db reader, at clock) (string, error)

// read opens the database for one command.
func (c *Commands) read(ctx context.Context, say saying) (string, error) {
	db, err := c.open()
	if err != nil {
		return "", err
	}
	defer db.Close()
	connecting, cancel := context.WithTimeout(ctx, connectWithin)
	defer cancel()
	if err := db.Ping(connecting); err != nil {
		return "", err
	}
	return say(ctx, db, clock{pytime.Now().In(c.zone), c.zoneName})
}

func (c *Commands) status(ctx context.Context, db reader, at clock) (string, error) {
	beats, err := db.Heartbeats(ctx)
	if err != nil {
		return "", err
	}
	risk, err := db.ShownRiskState(ctx)
	if err != nil {
		return "", err
	}
	login, there, err := db.SaxoLogin(ctx, c.saxo)
	if err != nil {
		return "", err
	}
	lines := []string{
		fmt.Sprintf("WATA at %s (%s)", at.say(at.now), at.zone),
		traderLine(beats["trader"], at),
		monitorLine(beats["position_monitor"], at),
		pauseLine(risk, at),
		saxoLine(login, there, at),
	}
	if c.capitalFeed {
		sign, err := db.CapitalFeedSign(ctx)
		if err != nil {
			return "", err
		}
		lines = append(lines, signLine("Capital.com feed", sign, feedSilentAfter, at))
	}
	if c.recorder {
		last, bars, err := db.RecorderSign(ctx)
		if err != nil {
			return "", err
		}
		sign := postgres.Sign{At: last, State: "recording " + count(bars, "instrument")}
		lines = append(lines, signLine("Price recorder", sign, recorderSilentAfter, at))
	}
	if c.engine {
		sign, err := db.EngineSign(ctx)
		if err != nil {
			return "", err
		}
		lines = append(lines, signLine("TA engine", sign, engineSilentAfter, at))
	}
	open, err := db.ShownPositions(ctx)
	if err != nil {
		return "", err
	}
	from, until := at.today()
	closed, err := db.ClosuresBetween(ctx, from, until)
	if err != nil {
		return "", err
	}
	lines = append(lines, positionsLine(open), todayLine(closed))
	if line := marketLine(market.Days(), at); line != "" {
		lines = append(lines, line)
	}
	return strings.Join(append(lines, releaseLine(market.News(), c.news, at)), "\n"), nil
}

func (c *Commands) positions(ctx context.Context, db reader, at clock) (string, error) {
	open, err := db.ShownPositions(ctx)
	if err != nil {
		return "", err
	}
	if len(open) == 0 {
		return fmt.Sprintf("No open position at %s (%s)", at.say(at.now), at.zone), nil
	}
	blocks := []string{fmt.Sprintf("%s at %s (%s)", count(len(open), "open position"), at.say(at.now), at.zone)}
	for _, position := range open {
		blocks = append(blocks, c.positionLines(position, at))
	}
	return strings.Join(blocks, "\n\n"), nil
}

func (c *Commands) day(ctx context.Context, db reader, at clock) (string, error) {
	from, until := at.today()
	closed, err := db.ClosuresBetween(ctx, from, until)
	if err != nil {
		return "", err
	}
	opened, err := db.OpenedBetween(ctx, from, until)
	if err != nil {
		return "", err
	}
	open, err := db.ShownPositions(ctx)
	if err != nil {
		return "", err
	}
	lines := []string{fmt.Sprintf("Today, %s (%s)", at.now.Format("Mon 2 Jan"), at.zone), todayLine(closed)}
	for _, trade := range closed {
		lines = append(lines, c.tradeLine(trade, at))
	}
	for _, position := range open {
		lines = append(lines, fmt.Sprintf("Open: %s since %s, live %s",
			side(position.Direction), at.say(position.OpenedAt), percent(position.Percent)))
	}
	last := fmt.Sprintf("Positions opened today: %d", opened)
	if c.most > 0 {
		last += fmt.Sprintf(" of %d a day at most", c.most)
	}
	return strings.Join(append(lines, last), "\n"), nil
}

func (c *Commands) signals(ctx context.Context, db reader, at clock) (string, error) {
	last, err := db.LastDecisions(ctx, lastSignals)
	if err != nil {
		return "", err
	}
	if len(last) == 0 {
		return "No signal in the journal", nil
	}
	lines := []string{fmt.Sprintf("Last %s (%s)", count(len(last), "signal"), at.zone)}
	for _, signal := range last {
		lines = append(lines, c.signalLine(signal, at))
	}
	return strings.Join(lines, "\n"), nil
}
