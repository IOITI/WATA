package restarts

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/services"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
)

// line is one of the scheduler's log that tells where it is in its life: which one, and when it was written. It is what
// tells its new start from the one before.
type line struct {
	which int // among lifeLines, -1 for none
	at    string
}

// The scheduler's log, and the lines of its life: at work, starting, stopped.
const schedulerLog = "wata-scheduler"

var lifeLines = []string{"WATA scheduler is running", "Started wata-scheduler application", "WATA scheduler stopped"}

const atWork = 0 // among them

// Rows gives one of the database's, nil for none or for a table that is not there yet.
type Rows interface {
	Object(ctx context.Context, sql string, arguments ...any) (*pyjson.Object, error)
}

// Others are WATA's services that answer the console, and the queues that the rest of them read.
type Others interface {
	LatestSignals(ctx context.Context) ([]*pyjson.Object, error)
	WatchlistHealth(ctx context.Context) (*pyjson.Object, error)
	Queues(ctx context.Context) ([]services.Queue, error)
}

// Work is where a service that was restarted is seen at work again.
type Work struct {
	Database    Rows
	Services    Others
	WatchlistOn bool // whether the trader asks the watchlist manager
	Logs        logs.Folder
}

// before is what is to be told apart from what comes after a restart.
func (w *Work) before(service string) (line, error) {
	if service != "scheduler" {
		return line{which: -1}, nil
	}
	return w.schedulers()
}

func (w *Work) schedulers() (last line, err error) {
	last.which, last.at, err = w.Logs.Last(schedulerLog, lifeLines...)
	return last, err
}

// seen says whether a service, running again since a moment, is at work, and what says so, or what is missing. An error is
// what kept it from being told.
func (w *Work) seen(ctx context.Context, service string, started time.Time, before line) (atWorkAgain bool, said string, err error) {
	switch service {
	case "trader", "position_monitor":
		began, err := w.moment(ctx, "SELECT started_at FROM service_heartbeat WHERE service = $1", service)
		if err != nil || began.Before(started) {
			return false, "No heartbeat of its new start yet", err
		}
		if service == "position_monitor" {
			if read, err := w.read(ctx, rabbit.Ops.Name); err != nil || !read {
				return false, "No consumer on " + rabbit.Ops.Name + " yet", err
			}
		}
		return true, "Beating again", nil
	case "web_server":
		signals, err := w.Services.LatestSignals(ctx)
		return err == nil, fmt.Sprintf("Answering, %s in store", deploy.Count(len(signals), "signal")), err
	case "watchlist_manager":
		if !w.WatchlistOn {
			return true, "Running; not used by the trader (disabled in the configuration)", nil
		}
		_, err := w.Services.WatchlistHealth(ctx)
		return err == nil, "Answering", err
	case "telegram":
		if read, err := w.read(ctx, rabbit.Telegram.Name); err != nil || !read {
			return false, "No consumer on " + rabbit.Telegram.Name + " yet", err
		}
		return true, "Consuming " + rabbit.Telegram.Name, nil
	case "scheduler":
		last, err := w.schedulers()
		if err != nil || last.which != atWork || last == before {
			return false, "No line of its new start in its log yet", err
		}
		return true, fmt.Sprintf("Running since %s (from its log)", last.at), nil
	case "price_recorder":
		last, err := w.moment(ctx, "SELECT ts FROM price_recorder_coverage ORDER BY ts DESC LIMIT 1")
		if err != nil || last.Before(started) {
			return false, "No bar recorded since its start yet", err
		}
		return true, "Recording", nil
	case "capital_feed":
		return w.stated(ctx, "SELECT started_at, state, detail FROM capital_feed_state WHERE id = 1", started)
	case "ta_engine":
		return w.stated(ctx, "SELECT started_at, state, detail FROM ta_engine_state WHERE id = 1", started)
	}
	return true, "Running", nil
}

// moment is the one a query gives, the zero one for none: it is before every start.
func (w *Work) moment(ctx context.Context, sql string, given ...any) (time.Time, error) {
	row, err := w.Database.Object(ctx, sql, given...)
	for _, value := range row.All() {
		at, _ := value.(time.Time)
		return at, err
	}
	return time.Time{}, err
}

// read says whether a queue has a consumer.
func (w *Work) read(ctx context.Context, queue string) (bool, error) {
	queues, err := w.Services.Queues(ctx)
	for _, one := range queues {
		if one.Name == queue {
			return one.Consumers > 0, err
		}
	}
	return false, err
}

// stated is what a service last wrote of itself, once it did since its start.
func (w *Work) stated(ctx context.Context, sql string, started time.Time) (bool, string, error) {
	state, err := w.Database.Object(ctx, sql)
	if began, is := state.Get("started_at").(time.Time); err != nil || !is || began.Before(started) {
		return false, "No state written since its start yet", err
	}
	return true, strings.TrimRight(state.Text("state")+": "+state.Text("detail"), ": "), nil
}
