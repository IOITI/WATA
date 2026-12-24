// Package webtoken is the command that shows the TradingView webhook's token, or makes a new one: watawebtoken, run in the
// web server's container. The admin's Credentials do the same, audited.
package webtoken

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/program/argparse"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/vault"
)

const (
	role = "web_server"
	// loggedAs is the command's name in the web server's log, where all it has to say but its answer goes.
	loggedAs = "__main__"
	// The credentials are waited for that long while the database cannot be read.
	longestWait = 30 * time.Second
)

var parser = argparse.Parser{
	Program: "python -m src.web_server.cli",
	Usage:   "usage: python -m src.web_server.cli [-h] [--display] [--new]\n",
	Help: `
WebServer Token CLI

options:
  -h, --help  show this help message and exit
  --display   Display the TradingView webhook's token
  --new       Rotate the TradingView webhook's token
`,
}

// Command does what the arguments ask, and gives the exit code: 0 once said, 1 when there is no token to say, 2 when it
// is not asked as above.
func Command(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	// The configuration is read before the line: without one, even -h says why it cannot be read.
	path := os.Getenv("WATA_CONFIG_PATH")
	if path == "" {
		fmt.Fprintln(wrong, "TypeError: stat: path should be string, bytes, os.PathLike or integer, not NoneType")
		return 1
	}
	c, err := config.Load(path)
	if err != nil {
		fmt.Fprintf(wrong, "%s: %s\n", config.KindOf(err), (&logging.Secrets{}).Redact(err.Error()))
		return 1
	}
	for _, warning := range c.Warnings {
		fmt.Fprintln(wrong, warning)
	}
	log, err := logging.Open(c, "wata-api")
	if err != nil {
		fmt.Fprintf(wrong, "%s: %s\n", config.KindOf(err), (&logging.Secrets{}).Redact(err.Error()))
		return 1
	}
	defer log.Close()
	log.Info("WATA Web-server API is running")

	renew := false
	line := parser
	line.Options = []argparse.Option{
		{Name: "--display", Set: func([]string) error { return nil }},
		{Name: "--new", Set: func([]string) error { renew = true; return nil }},
	}
	if code, ends := line.Parse(arguments, out, wrong); ends {
		return code
	}
	if err := answer(ctx, c, log, renew, out); err != nil {
		var none *noToken
		if errors.As(err, &none) {
			fmt.Fprintf(out, "Error: %s\n", none)
			return 1
		}
		logging.Named(log.Logger, loggedAs).Log(ctx, slog.LevelError, fmt.Sprintf("Error: %s", err))
		return 1
	}
	return 0
}

// noToken is that the service has none to show.
type noToken struct{ why string }

func (n *noToken) Error() string { return n.why }

func answer(ctx context.Context, c *config.Config, log *logging.Log, renew bool, out io.Writer) error {
	again, err := config.Load(c.Path)
	if err != nil {
		return fmt.Errorf("%s: %w", config.KindOf(err), err)
	}
	for _, warning := range again.Warnings {
		logging.Named(log.Logger, "src.configuration").Warn(warning)
	}
	db, err := postgres.Occasional(again, log.Logger)
	if err != nil {
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	defer db.Close()
	reader := program.Credentials(role, db, again, log)
	read := reader.ReadWaiting(ctx, longestWait)
	if err := ctx.Err(); err != nil {
		return err
	}
	tokens := reader.WebTokens(read)
	if !renew {
		token, err := tokens.Webhook()
		if err != nil {
			return &noToken{err.Error()}
		}
		fmt.Fprintf(out, "TradingView webhook token: %s\n", token)
		fmt.Fprintln(out, "\nUse it in your webhook URL as a query parameter:")
		fmt.Fprintln(out, "Example: https://your-server.com/webhook?token=YOUR_TOKEN")
		return nil
	}
	public, err := reader.Keys.Public()
	if err != nil {
		return err
	}
	if len(public) == 0 {
		token := vault.NewToken()
		if err := reader.KeepTokenFile(token); err != nil {
			return err
		}
		fmt.Fprintln(out, "New TradingView webhook token, in the token file (no keys on this server yet):")
		fmt.Fprintf(out, "Token: %s\n", token)
		return nil
	}
	value := vault.Rotated(read.Value(vault.WebhookToken), pytime.Now())
	row, err := vault.SealRow(vault.WebhookToken, value, "console", reader.Keys)
	if err != nil {
		return err
	}
	if err := db.KeepCredential(ctx, row); err != nil {
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	token, _ := value.Get("token").(string)
	fmt.Fprintln(out, "New TradingView webhook token, kept in PostgreSQL:")
	fmt.Fprintf(out, "Token: %s\n", token)
	fmt.Fprintf(out, "The one before is still accepted for %d minutes: change TradingView's alerts meanwhile, then restart "+
		"the web server (System page, or watastop and watastart).\n", int(vault.Grace(vault.WebhookToken).Minutes()))
	return nil
}
