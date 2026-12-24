package admin

import (
	"path/filepath"

	"github.com/IOITI/wata/internal/admin/luxalgo"
	"github.com/IOITI/wata/internal/program"
)

// luxalgo puts together the LuxAlgo Library: its pages, and while admin.luxalgo_enabled the client of LuxAlgo's server,
// the sign-in to an account and the checks of its indicators.
func (c *console) luxalgo() {
	scripts := c.shelf.Shelf.Scripts
	pages := &luxalgo.Pages{
		Scripts: scripts, Origins: c.shelf.Shelf.Origins, Details: c.shelf.Shelf.Details, Checks: c.shelf.Checks, Desk: c.desk, Log: c.as("routers.luxalgo"),
		Knowledge: luxalgo.Knowledge{
			Scripts: scripts, Rules: c.shelf.Rules, Origins: c.shelf.Shelf.Origins, Compat: luxalgo.NewStore(c.Scripts),
			Checks: luxalgo.SummariesOf(c.shelf.Checks), Agent: c.Agent, BacktestsOn: c.BacktestsOn,
		},
	}
	c.library = pages
	c.add(pages)
	if !c.LuxAlgoOn {
		return
	}
	pages.SignIn = luxalgo.NewSignIn(c.vault)
	pages.LuxAlgo = luxalgo.New(c.as("luxalgo"), pages.SignIn.Bearer)
	c.atEnd(pages.LuxAlgo.Close)
	pages.Checker = luxalgo.NewChecker(pages.Knowledge.Compat, pages.LuxAlgo, c.studies, c.shelf.Checks,
		filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs"), c.as("luxalgo_compat"))
	c.behind(pages.Checker.Run)
	c.shelf.LuxAlgo = luxalgo.Reader{Client: pages.LuxAlgo}
}
