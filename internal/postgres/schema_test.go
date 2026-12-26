package postgres_test

import (
	"context"
	"sync"
	"testing"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
)

// The services start in the same second, each making the tables that it finds missing. PostgreSQL's IF NOT EXISTS does not
// bear that: one of them fails on what another is making.
func TestServicesThatStartTogetherMakeTheTables(t *testing.T) {
	s := postgrestest.Start(t, nil)
	for range 5 {
		s.SQL("DROP SCHEMA public CASCADE")
		s.SQL("CREATE SCHEMA public")
		var starting sync.WaitGroup
		for range 6 {
			db := s.Database().Open(t, nil)
			starting.Go(func() {
				for _, create := range []func(context.Context) error{db.CreateTables, db.CreatePriceTables, db.CreateCapitalTables, db.CreateEngineTables} {
					if err := create(t.Context()); err != nil {
						t.Error(err)
					}
				}
			})
		}
		starting.Wait()
	}
}
