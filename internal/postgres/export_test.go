package postgres

// The times of a Glance, which the tests hold to Python's.
const (
	GlanceConnects = glanceConnects
	GlanceReads    = glanceReads
)

// Write runs a statement on a Glance's own connection, which no command can do.
func (g *Glance) Write(sql string) error {
	_, err := g.db.exec(g.ctx, sql)
	return err
}
