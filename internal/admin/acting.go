package admin

import (
	"github.com/IOITI/wata/internal/admin/actions"
	"github.com/IOITI/wata/internal/admin/saxologin"
)

// acting puts together what the operator does to WATA from the pages, and the login to Saxo they renew.
func (c *console) acting() {
	login := &saxologin.Login{Config: c.config, Rows: c.reader, Writer: c.writer, Vault: c.credentials}
	c.health.Login = login.Known
	c.add(&saxologin.Pages{Desk: c.desk, Login: login, Log: c.as("routers.saxo")})
	c.add(&actions.Pages{
		Desk: c.desk, Services: c.services, Hub: c.hub, Proposed: c.proposed, Entries: c.writer, Position: c.position,
		Saxo: login, Indices: c.indices(),
	})
}
