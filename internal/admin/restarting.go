package admin

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/restarts"
	"github.com/IOITI/wata/internal/pyjson"
)

// restarting puts together the services' pages: what each does and runs without, and their restarts by the control service.
func (c *console) restarting() {
	control := restarts.NewControl()
	c.atEnd(control.Close)
	beats := health.Database{DB: c.reader}.Beats
	c.guards = &restarts.Guards{
		ConfigPath: c.ConfigPath,
		Positions: func(ctx context.Context) ([]*pyjson.Object, error) {
			open, _, err := c.book.Positions(ctx, book.Asked{Status: book.Open, Limit: 500})
			return open, err
		},
		Beats:     beats,
		LiveRules: c.liveRules,
		// All three are made after this.
		Backtests: func() int { return c.runs.UnderWay() },
		Study:     func() bool { return c.studies.Busy() },
		Requests: func() int {
			if c.agent == nil {
				return 0
			}
			return c.agent.UnderWay()
		},
	}
	plans := &restarts.Plans{
		Control: control, Situation: c.guards.Situation, Publish: c.hub.Publish, Notify: c.telegram.Send, Log: c.as("service_restart"),
		Work: &restarts.Work{Database: c.reader, Services: c.services, WatchlistOn: c.services.WatchlistOn, Logs: logs.Folder(c.Logs)},
	}
	c.atEnd(plans.Close)
	c.plans = plans
	pages := &restarts.Pages{
		Desk: c.desk, Proposed: c.proposed, Control: control, Plans: plans, Situation: c.guards.Situation,
		Saves:     func() restarts.Saves { return restarts.SavesOf(c.editor) },
		AsOf:      func(moment time.Time) (*pyjson.Object, bool) { return c.editor.AsOf(moment) },
		Deploying: func() bool { return c.releases.Applying(c.releases.Status()).Len() > 0 },
		ActionsOn: c.ActionsOn, Started: time.Now(),
	}
	c.operator.restarts = pages.Needed
	c.dashboard.RunsWith = func(ctx context.Context) (*pyjson.Object, bool) { return pages.RunsWith(ctx, "position_monitor") }
	c.add(pages)
}
