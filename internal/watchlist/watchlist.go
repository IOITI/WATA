// Package watchlist keeps the turbos to buy ready for the trader: the best of each index, one for each direction, chosen
// again at each quote of Saxo's. A search takes a second or more; the trader has its turbo in a few milliseconds.
package watchlist

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/access"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/web"
)

const (
	role = "watchlist_manager"
	// idle is how long a connection is kept without a request. The trader asks every 30 s between signals: a trade's own
	// question then opens none.
	idle = 75 * time.Second
)

// Service gives the watchlist manager as a program, answering at listen when it is given one: a test's.
func Service(listen string) program.Service {
	return func(ctx context.Context, c *config.Config, log *logging.Log) error {
		own := logging.Named(log.Logger, "__main__")
		own.Info("--- Starting WATA Watchlist Manager v" + program.Version() + " ---")
		db, err := postgres.Occasional(c, log.Logger)
		if err != nil {
			return err
		}
		defer db.Close()
		reader := program.Credentials(role, db, c, log)
		// They are waited for while the database cannot be read: the trader searches by itself meanwhile.
		exchange, err := access.Open(ctx, access.Options{Reader: reader, Credentials: reader.ReadWaiting(ctx, 0), Rows: db, Log: log})
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, saxo.ErrNoAccount):
			return errors.New("No Saxo accounts returned for watchlist manager startup")
		case err != nil:
			return err
		}
		defer exchange.Close()

		m := newManager(c, finder.New(c, exchange, exchange.Account, log.Logger), log.Logger)
		m.stream = stream.New(followed(c, exchange, m.takePrices, log.Logger))
		faults := log.ForDocker()
		return m.run(ctx, func() error {
			defer own.Info("--- Shutting down WATA Watchlist Manager ---")
			return web.Serve(ctx, m.handler(faults), web.Serving{
				Address: cmp.Or(listen, addressOf(c)), Idle: idle, Seen: os.Stdout, Clean: log.Secrets.Redact, Log: faults,
			})
		})
	}
}

// followed is how the prices are followed.
func followed(c *config.Config, in *access.Access, take func(context.Context, stream.Prices) error, log *slog.Logger) stream.Options {
	seconds := func(name string, otherwise float64) time.Duration {
		return time.Duration(c.Number("trade.config.general.streaming."+name, otherwise) * float64(time.Second))
	}
	return stream.Options{
		Client: in, Environment: in.Environment(), Account: in.Account, Log: log, Prices: take,
		RefreshEvery:   time.Duration(c.Whole("trade.config.general.streaming.refresh_rate_ms", 1000)) * time.Millisecond,
		AuthoriseEvery: seconds("reauth_interval_seconds", 900),
		RetryAfter:     seconds("reconnect_delay_seconds", 1),
		RetryAtMost:    seconds("max_reconnect_delay_seconds", 30),
	}
}

func addressOf(c *config.Config) string {
	return net.JoinHostPort(c.Text(settings+".api_host", "0.0.0.0"), strconv.Itoa(c.Whole(settings+".api_port", 8081)))
}

func (m *manager) handler(faults *slog.Logger) http.Handler {
	server := web.NewServer(faults, nil)
	server.Get("/healthz", m.health)
	server.Get("/watchlist/best", m.best)
	return server
}

// health says what is ready, for the admin and for a deploy: 503 while nothing is.
func (m *manager) health(*http.Request, *struct{}) (any, error) {
	is, state := m.state()
	status := http.StatusOK
	if !is {
		status = http.StatusServiceUnavailable
	}
	return web.JSON(status, state, nil)
}

type asked struct {
	Index      string `query:"indice" default:""`
	Underlying string `query:"underlying_uic" default:""`
	Direction  string `query:"direction" pattern:"^(long|short)$"`
}

// best gives the turbo to buy now.
func (m *manager) best(_ *http.Request, in *asked) (any, error) {
	if in.Index == "" && in.Underlying == "" {
		return nil, web.Refuse(http.StatusBadRequest, "Either 'indice' or 'underlying_uic' must be provided")
	}
	ready := m.ready(in.Index, in.Underlying, direction(in.Direction))
	if ready == nil {
		return nil, web.Refuse(http.StatusNotFound, "No cached turbo available for the requested key")
	}
	return ready, nil
}
