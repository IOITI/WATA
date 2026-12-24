package admin

import (
	"time"

	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/admin/dayindicator"
	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/research/experiments"
)

// files are the stores of the files that several parts of the console write. There is one of each, made here and nowhere
// else: a store holds its own lock, and two of them over one file would undo each other's changes. A rule that the
// operator takes out of live as Claude saves another would be live again.
type files struct {
	scripts  *pine.Scripts
	rules    *rulehistory.Store // the signal rules: a change of what one runs goes in its history
	origins  *indicators.Origins
	details  *indicators.Details
	journal  *experiments.Journal // Claude's experiments, and the lock box
	verdicts *verdicts.Store      // what the AI agent concluded on a run, a rule, a day...
	queue    *queue.Queue         // the hypotheses to try
}

func (c *console) stores() files {
	scripts := pine.NewScripts(c.Scripts)
	return files{
		scripts: scripts,
		rules:   &rulehistory.Store{Rules: pine.NewRules(scripts), History: rulehistory.New(c.Scripts, c.as("rule_history"))},
		origins: indicators.NewOrigins(c.Scripts), details: indicators.NewDetails(scripts),
		journal: experiments.Server(c.Backtests), verdicts: verdicts.New(c.Agent), queue: queue.New(c.Agent, time.Now),
	}
}

// drawn is where a day is drawn from with the script that ran on it.
func (f files) drawn() dayindicator.Source {
	return dayindicator.Source{Scripts: f.scripts, Rules: f.rules.Rules, History: f.rules.History}
}
