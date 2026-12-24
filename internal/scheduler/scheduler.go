// Package scheduler is the service that does things at their hour: the close of the day, handed to the web server as a
// signal; the daily report, asked of the position monitor; and what is said each morning of what runs out, a calendar
// or the server's disk.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/telegram"
)

const (
	role = "scheduler"
	// Without the credentials, a close is refused and said; without the schedule, it is not even tried.
	credentialsWithin = 2 * time.Minute
	// Where the host leaves its hourly sample of the disk (watadisk), in WATA's folder.
	diskSample = "var/lib/disk/latest.json"
	// A message that RabbitMQ does not take is tried again for so long: the report asked at 22:00 is still the day's then.
	keptFor = 2 * time.Hour
)

// Run is the service, a program.Service.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	s, err := newService(c, log.Logger)
	if err != nil {
		return err
	}
	s.settings, s.sample = os.Getenv("WATA_CONFIG_PATH"), filepath.Join(program.Root(), diskSample)
	db, err := postgres.Occasional(c, log.Logger)
	if err != nil {
		return err
	}
	defer db.Close()
	s.run(ctx, func() {
		credentials := program.Credentials(role, db, c, log)
		s.token = credentials.WebTokens(credentials.ReadWaiting(ctx, credentialsWithin)).Internal
	})
	return nil
}

// run does the jobs until ctx ends, once ready has what they need.
func (s *service) run(ctx context.Context, ready func()) {
	// The hours are set first: what falls due while the credentials are waited for is done as soon as they are there.
	jobs := s.agenda()
	jobs.plan(pytime.Now())
	ready()
	s.log.Info("WATA scheduler is running")
	jobs.run(ctx, s.log)
	s.log.Info("WATA scheduler stopped")
}

// service is what the jobs share.
type service struct {
	log *slog.Logger

	trading  *time.Location // the trading timezone, of the daily report and the mornings
	closes   bool           // whether the positions are sold at an hour, which is so of day trading alone
	close    hour           // that hour, by the clocks of the market's hours
	endHour  int            // the end of the trading hours, by the same
	releases *market.NewsRule
	settings string // config.json, read again each morning
	sample   string // the newest sample of the disk

	token func() (string, error) // the web server's, for the services that call it
	post  func(ctx context.Context, signal *pyjson.Object, token string) error
	put   func(ctx context.Context, queue rabbit.Queue, message []byte) error

	closedEarly pytime.Date // the last day whose early close was sent
	untaken     []untaken   // the oldest first
}

// untaken is a message that RabbitMQ has not taken yet, and until when it is worth it.
type untaken struct {
	queue   rabbit.Queue
	message []byte
	until   time.Time
}

func newService(c *config.Config, log *slog.Logger) (*service, error) {
	s, err := planned(c, log)
	if err != nil {
		return nil, err
	}
	s.post = toWebServer(c)
	s.put = toQueue(rabbit.FromConfig(c, log))
	return s, nil
}

// planned is the service with its hours, and no way yet to send anything.
func planned(c *config.Config, log *slog.Logger) (*service, error) {
	name := c.Text("trade.config.general.timezone", "Europe/Paris")
	lines, wrong := rules.Lines(name, c.Rule("risk_management"))
	for _, line := range lines {
		log.Info(line)
	}
	if wrong != nil {
		return nil, wrong
	}
	trading, err := pytime.Zone(name)
	if err != nil {
		return nil, err
	}
	hours := c.Rule("market_hours")
	zone := trading
	if other, _ := hours.Get("timezone").(string); other != "" {
		if zone, err = pytime.Zone(other); err != nil {
			return nil, err
		}
	}
	end, _ := pyjson.Whole(hours.Get("trading_end_hour"))
	s := &service{log: log, trading: trading, endHour: int(end)}
	if sale := c.Rule("day_trading"); sale == nil { // which the configuration does without in another trading mode
		log.Warn("No close of the day: the configuration has no day_trading rule")
	} else {
		at, _ := sale.Get("close_position_time").(string)
		if s.close, err = hourOf(at, zone); err != nil {
			return nil, err
		}
		s.closes = true
	}
	if rule := c.Rule("macro_news"); rule != nil {
		releases, err := market.NewsRuleFrom(rule)
		if err != nil {
			return nil, err
		}
		s.releases = &releases
	}
	return s, nil
}

// agenda is what the service does, and when.
func (s *service) agenda() agenda {
	evening, morning := hour{market.Clock{Hour: 22}, s.trading}, hour{market.Clock{Hour: 9}, s.trading}
	all := agenda{
		{do: s.askReport, next: evening.daily},
		{do: s.sayReleases, next: morning.daily},
		{do: s.sayMarketDays, next: morning.daily},
		{do: s.sayDisk, next: morning.daily},
	}
	if s.closes {
		all = append(all, &job{do: s.closeDay, next: s.close.daily}, &job{do: s.closeEarly, next: everyMinute})
	}
	return append(all, &job{do: s.sendAgain, next: everyMinute})
}

func (s *service) today() pytime.Date { return pytime.DateOf(pytime.Now().In(s.trading)) }

// askReport asks the position monitor for the day's report.
func (s *service) askReport(ctx context.Context) {
	const never = "2024-05-09T12:26:00Z" // moments the monitor does not read
	s.send(ctx, rabbit.Ops, pyjson.MustMarshal(pyjson.Obj(
		"action", "daily_stats", "indice", "n/a", "signal_timestamp", never, "alert_timestamp", never,
		"mqsend_timestamp", pytime.Now().Format(pytime.Zulu),
	), pyjson.Style{}))
}

// sayReleases warns that the calendar of US releases runs out, while no entry is made around them.
func (s *service) sayReleases(ctx context.Context) {
	if s.releases != nil {
		s.warn(ctx, market.News().Upkeep(s.today(), s.releases.Kinds))
	}
}

// sayMarketDays warns that the calendar of the US market's holidays and early closes runs out.
func (s *service) sayMarketDays(ctx context.Context) { s.warn(ctx, market.Days().Upkeep(s.today())) }

func (s *service) warn(ctx context.Context, said string) {
	if said != "" {
		s.tell(ctx, "⚠️ WATA: "+said+".")
	}
}

// sayDisk warns that the server's disk is low, or no longer sampled, by the alarm levels of the configuration as it is
// now.
func (s *service) sayDisk(ctx context.Context) {
	settings, _ := jsonfile.Object(s.settings) // without them, the usual levels
	latest, _ := jsonfile.Object(s.sample)     // without it, there is nothing to say
	if said := disk.MorningLine(latest, settings, pytime.Now()); said != "" {
		s.tell(ctx, said)
	}
}

// closeDay sends the signal that sells what is held.
func (s *service) closeDay(ctx context.Context) {
	now := pytime.Now().Format(pytime.Zulu)
	s.signal(ctx, pyjson.Obj("action", "close-position", "indice", "n/a", "signal_timestamp", now, "alert_timestamp", now))
}

// closeEarly is the close of a day on which the US market closes early: as long before it as the usual close is before
// the end of the trading hours. It is looked for each minute, in the two minutes after its moment.
func (s *service) closeEarly(ctx context.Context) {
	now := pytime.Now()
	moment := pytime.Timestamp(now)
	today := market.NewYorkDay(moment)
	early, is := market.Days().EarlyClose(today)
	if !is || s.closedEarly == today {
		return
	}
	sale := market.Days().SaleMoment(pytime.DateOf(now.In(s.close.zone)), s.close.Clock, s.close.zone, s.endHour)
	if sale <= moment && moment < sale+120 {
		s.closedEarly = today
		s.log.Info("Early close of the US market today: closing positions (" + early.Name + ")")
		s.closeDay(ctx)
	}
}

// tell says a line on Telegram, through the queue of the telegram service.
func (s *service) tell(ctx context.Context, text string) {
	s.send(ctx, rabbit.Telegram, telegram.Message(text))
}

// send puts a message in a queue. One that RabbitMQ does not take is said in the log, and tried again each minute.
func (s *service) send(ctx context.Context, queue rabbit.Queue, message []byte) {
	if !s.sent(ctx, queue, message) {
		s.untaken = append(s.untaken, untaken{queue, message, pytime.Now().Add(keptFor)})
	}
}

func (s *service) sent(ctx context.Context, queue rabbit.Queue, message []byte) bool {
	ctx, cancel := program.Grace(ctx, putAtStop)
	defer cancel()
	if err := s.put(ctx, queue, message); err != nil {
		s.log.Error("Failed to connect to RabbitMQ: " + err.Error())
		return false
	}
	s.log.Info(fmt.Sprintf("Send message to channel %s, message %s", queue.Name, message))
	return true
}

// sendAgain tries what RabbitMQ did not take, the oldest first and until it refuses one: it is still down then.
func (s *service) sendAgain(ctx context.Context) {
	for len(s.untaken) > 0 {
		first := s.untaken[0]
		if pytime.Now().After(first.until) {
			s.log.Error(fmt.Sprintf("Given up, RabbitMQ not having taken it for %s: a message to channel %s, %s", keptFor, first.queue.Name, first.message))
		} else if !s.sent(ctx, first.queue, first.message) {
			return
		}
		s.untaken = s.untaken[1:]
	}
}
