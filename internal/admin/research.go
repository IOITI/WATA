package admin

import "github.com/IOITI/wata/internal/admin/export"

// researchFiles puts together the writing of each finished day for a research machine. The Backtests page, which switches
// it, shows it.
func (c *console) researchFiles() {
	c.research = &export.Export{
		Prices: c.Prices, ConfigPath: c.ConfigPath, Version: c.version, DB: c.reader, Log: c.as("research_export"),
	}
	if c.BacktestsOn {
		c.behind(c.research.Keep)
	}
}
