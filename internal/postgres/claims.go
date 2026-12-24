package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
)

const (
	// saleClaims is the first number of the locks that the sales take, the second being the position's.
	saleClaims = 0x57415441
	// claimWithin is how long a sale may wait for its claim, and claimsRest how long the database is left alone once it did
	// not answer one.
	claimWithin = 250 * time.Millisecond
	claimsRest  = 5 * time.Second
	// givenWithin is how long a claim has to be given back.
	givenWithin = time.Second
	// othersMost is how long another service may have a position that this one goes on asking for: a sale and its record take a
	// few seconds, and a service that hangs keeps no position from being sold. Asked for again after othersRest, it is asked
	// for anew.
	othersMost = 20 * time.Second
	othersRest = 5 * time.Second
)

// Claims keep two services from selling one position at the same moment. Each takes the position before it sends its order,
// and gives it back once the sale is written down, or has failed.
//
// They are advisory locks of the server, held by one connection of their own: when it ends, with its service or for any
// other reason, all it held are free. A sale never waits for them for long, nor depends on them: while the database does not
// answer, each service sells as if it were alone, and Saxo refuses the second order.
type Claims struct {
	connect func(ctx context.Context) (*pgx.Conn, error)
	log     *slog.Logger

	turn      chan struct{} // held by the one that uses what follows
	line      *pgx.Conn
	held      map[string]bool
	others    waits
	restUntil time.Time
}

// waits are the positions that another service had when they were asked for: since when, and when last.
type waits map[string]struct{ since, last time.Time }

// tooLong notes that a position was asked for in vain, and says whether it has been for too long.
func (w waits) tooLong(positionID string, now time.Time) bool {
	one := w[positionID]
	if now.Sub(one.last) > othersRest {
		one.since = now
	}
	one.last = now
	w[positionID] = one
	return now.Sub(one.since) >= othersMost
}

// Claims makes a service's. The connection is opened at once, beside, so that the first sale finds it.
func (db *DB) Claims() *Claims {
	settings := db.pool.Config().ConnConfig
	// A command given up ends its connection at once, where the pool's waits for the server to say that it cancelled it.
	settings.BuildContextWatcherHandler = func(c *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.DeadlineContextWatcherHandler{Conn: c.Conn()}
	}
	c := &Claims{
		connect: func(ctx context.Context) (*pgx.Conn, error) { return pgx.ConnectConfig(ctx, settings) },
		log:     db.log, turn: make(chan struct{}, 1), held: map[string]bool{}, others: waits{},
	}
	c.turn <- struct{}{}
	go func() {
		defer c.done()
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		_ = c.open(ctx) // the first claim tries again
	}()
	return c
}

func (c *Claims) done() { <-c.turn }

func (c *Claims) begin(ctx context.Context) bool {
	select {
	case c.turn <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Claims) open(ctx context.Context) (err error) {
	if c.line != nil && !c.line.IsClosed() {
		return nil
	}
	clear(c.held) // they were free as soon as it closed
	c.line, err = c.connect(ctx)
	return err
}

// Take claims a position. It says no when another service has it, and only then: not for longer than such a sale takes.
func (c *Claims) Take(ctx context.Context, positionID string) (mine bool) {
	ctx, cancel := context.WithTimeout(ctx, claimWithin)
	defer cancel()
	if !c.begin(ctx) {
		return true
	}
	defer c.done()
	if c.held[positionID] || time.Now().Before(c.restUntil) {
		return true
	}
	mine, err := c.take(ctx, positionID)
	if err != nil && ctx.Err() == nil { // most likely the server closed the connection since the claim before this one
		mine, err = c.take(ctx, positionID)
	}
	if err != nil {
		c.restUntil = time.Now().Add(claimsRest)
		c.log.Warn(fmt.Sprintf("Could not claim position %s among the services: %s. It is sold without.", positionID, inWords(ctx, err)))
		return true
	}
	if mine {
		delete(c.others, positionID)
		return true
	}
	if !c.others.tooLong(positionID, time.Now()) {
		return false
	}
	c.log.Warn(fmt.Sprintf("Another service has had position %s for over %d s. It is sold without its claim.", positionID, int(othersMost.Seconds())))
	return true
}

func (c *Claims) take(ctx context.Context, positionID string) (mine bool, err error) {
	if err := c.open(ctx); err != nil {
		return false, err
	}
	err = c.line.QueryRow(ctx, "SELECT pg_try_advisory_lock($1::int, hashtext($2::text))", saleClaims, positionID).Scan(&mine)
	if err != nil {
		c.hangUp()
		return false, err
	}
	if mine {
		c.held[positionID] = true
	}
	return mine, nil
}

// Give gives a position back, beside: nothing waits for it. One that was not taken is nothing to give.
func (c *Claims) Give(positionID string) {
	go func() {
		c.turn <- struct{}{} // whoever has it is held to a time: one never given back would keep the others from selling
		defer c.done()
		if !c.held[positionID] {
			return
		}
		delete(c.held, positionID)
		ctx, cancel := context.WithTimeout(context.Background(), givenWithin)
		defer cancel()
		if _, err := c.line.Exec(ctx, "SELECT pg_advisory_unlock($1::int, hashtext($2::text))", saleClaims, positionID); err != nil {
			c.hangUp()
		}
	}()
}

func (c *Claims) hangUp() {
	ctx, cancel := context.WithTimeout(context.Background(), givenWithin)
	defer cancel()
	_ = c.line.Close(ctx)
}

// Close gives all of them back.
func (c *Claims) Close() {
	c.turn <- struct{}{}
	defer c.done()
	if c.line != nil {
		c.hangUp()
	}
}
