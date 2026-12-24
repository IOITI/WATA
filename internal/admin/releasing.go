package admin

import "github.com/IOITI/wata/internal/admin/releases"

// releasing puts together the Release page: what watadeploy says of the containers, and the operator's requests to it.
func (c *console) releasing() {
	status, folder := releases.Here()
	c.releases = &releases.Releases{
		StatusFile: status, Folder: folder, ConfigPath: c.ConfigPath,
		Notify: c.telegram.Send, Publish: c.hub.Publish, Log: c.as("release"),
	}
	c.behind(c.releases.Keep)
	c.operator.release = c.releases.Summary
	c.cleanups.Releases = c.releases
	c.releasePages = &releases.Pages{Releases: c.releases, Desk: c.desk, Situation: c.guards.Situation, ActionsOn: c.ActionsOn}
	c.add(c.releasePages)
}
