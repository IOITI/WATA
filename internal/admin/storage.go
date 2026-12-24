package admin

import (
	"cmp"
	"os"
	"path/filepath"

	"github.com/IOITI/wata/internal/admin/storage"
	"github.com/IOITI/wata/internal/program"
)

// storage puts together the console's Disk page: the samples of watadisk, what is said of them, and the cleanups. The
// releases, the backtests and the studies are given to the cleanups as those parts are made.
func (c *console) storage() {
	watch := &storage.Watch{
		ConfigPath: c.ConfigPath, Prices: c.Prices, State: c.Folder() + "/disk",
		Root:   cmp.Or(os.Getenv("WATA_DISK_PATH"), filepath.Join(program.Root(), "var", "lib", "disk")),
		Notify: c.telegram.Send, Publish: c.hub.Publish, Log: c.as("disk"),
	}
	c.health.Disk = watch.Health
	c.behind(watch.Keep)
	c.cleanups = &storage.Cleanups{Watch: watch}
	c.add(&storage.Pages{Desk: c.desk, Cleanups: c.cleanups, ActionsOn: c.ActionsOn})
}
