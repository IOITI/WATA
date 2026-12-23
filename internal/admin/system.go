package admin

import (
	"context"
	"slices"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/system"
	"github.com/IOITI/wata/internal/pyjson"
)

// system puts together what the console shows of WATA as it runs.
func (c *console) system() {
	db, folder := health.Database{DB: c.reader}, logs.Folder(c.Logs)
	c.health = &health.Health{
		Version: c.version, ConfigPath: c.ConfigPath, Zone: c.Zone, Logs: folder, Services: c.services, Database: db,
		LiveIndices: func() []string { return nil },
		Login:       func(context.Context) (health.Login, error) { return health.Login{}, nil },
		News:        health.AtNews(c.config, c.Zone),
		Days:        health.AtDays(c.Zone),
		Backups:     health.AtBackups(c.Backups, c.Zone),
	}
	c.watcher.Sources.Health = func(ctx context.Context) []health.Entry { return c.health.Look(ctx).Entries }
	c.watcher.Sources.Login = func(ctx context.Context) (health.Login, error) { return c.health.Login(ctx) }
	c.add(&system.Pages{
		Desk: c.desk, Health: c.health, Services: c.services, Hub: c.hub, Logs: folder, Secrets: c.log.Secrets,
		Failures: &logs.Failures{Log: c.as("client_errors")}, Indices: c.indices(),
	})
}

// indices are those the trader takes, in the configuration's order.
func (c *console) indices() []string {
	taken, _ := c.config.Rule("allowed_indices").Get("indice_ids").(*pyjson.Object)
	return slices.Collect(taken.Keys())
}
