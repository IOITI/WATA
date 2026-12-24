package saxologin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/program/terminal"
	"github.com/IOITI/wata/internal/pytext"
)

// How the command's lines of log are written.
const consoleFormat = "%(asctime)s - %(name)s - %(levelname)s - %(message)s"

// console is watasaxoauth at work.
type console struct {
	out   io.Writer
	wrong io.Writer
	log   *logging.Log
	ask   func(context.Context) (string, error)
}

// Command is watasaxoauth, run in the trader's container: a Saxo login's code handed over to the services that log in to
// Saxo. It gives the address of Saxo's login page, then takes the address Saxo sent the browser back to, or the code
// alone, unseen. It exits with 0 once the code is handed over, and 1 otherwise.
func Command(ctx context.Context, out, wrong io.Writer) int {
	c := &console{
		out: out, wrong: wrong, log: logging.Console(wrong, consoleFormat, slog.LevelInfo),
		ask: terminal.New(wrong).Secret,
	}
	return c.run(ctx)
}

func (c *console) run(ctx context.Context) int {
	log := logging.Named(c.log.Logger, "saxo_auth_cli")
	path := os.Getenv("WATA_CONFIG_PATH")
	if path == "" {
		log.Error("WATA_CONFIG_PATH environment variable not set")
		fmt.Fprintln(c.out, "Error: WATA_CONFIG_PATH environment variable not set")
		return 1
	}
	err := c.login(ctx, path)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errSaid):
		return 1
	}
	if ctx.Err() != nil {
		fmt.Fprintln(c.out, "\nOperation cancelled by user")
		return 1
	}
	kind, said := c.said(err)
	log.Error(fmt.Sprintf("Error: %s: %s", kind, said))
	fmt.Fprintf(c.out, "Error: %s\n", said)
	return 1
}

// classed is an error under the name of the class Python raises for it.
type classed struct {
	kind string
	error
}

// said gives the class and the sentence of an error.
func (c *console) said(err error) (kind, said string) {
	if errors.Is(err, terminal.ErrEnd) {
		return "EOFError", ""
	}
	var named classed
	if errors.As(err, &named) {
		return named.kind, named.Error()
	}
	switch {
	case refuse.Is(err, refuse.Invalid):
		return "InvalidRequest", err.Error()
	case refuse.Is(err, refuse.NotPossible):
		return "NotPossible", err.Error()
	}
	if kind, said = pytext.OSErrorKind(err); kind != "" {
		return kind, said
	}
	return postgres.Kind(err), err.Error()
}

func (c *console) login(ctx context.Context, path string) error {
	settings, err := config.Load(path)
	if err != nil {
		return classed{config.KindOf(err), err}
	}
	for _, warning := range settings.Warnings {
		logging.Named(c.log.Logger, "src.configuration").Warn(warning)
	}
	tokens, is := settings.Value("authentication.persistant.token_path").(string)
	if !is {
		return classed{"TypeError", errors.New("authentication.persistant.token_path is no path in the configuration")}
	}
	if _, err := os.Stat(tokens); err == nil {
		// Not moved into PostgreSQL yet: the services read the code of a file, as before.
		return c.toFile(ctx, filepath.Dir(tokens))
	}
	db, err := postgres.Occasional(settings, c.log.Logger)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return err
	}
	environment, err := c.handOver(ctx, &Login{
		Config: settings, Rows: db, Writer: db, Vault: program.Credentials("", db, settings, c.log),
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Code handed over for the %s account: a service exchanges it within seconds and says so on Telegram.\n", environment)
	return nil
}

func (c *console) toFile(ctx context.Context, folder string) error {
	fmt.Fprintln(c.out, "Please enter the Saxo Bank authorization code (will not be shown in terminal):")
	code, err := c.ask(ctx)
	if err != nil {
		return err
	}
	log := logging.Named(c.log.Logger, "saxo_auth_cli")
	if code == "" {
		log.Error("No authorization code provided")
		fmt.Fprintln(c.out, "Error: Authorization code is required")
		return errSaid
	}
	path := filepath.Join(folder, "saxo_auth_code.txt")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(code), 0o666); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	log.Info("Authorization code saved to " + path)
	fmt.Fprintln(c.out, "Authorization code saved successfully! The application will now continue with the authentication process.")
	return nil
}

// errSaid ends a command whose words are all said.
var errSaid = errors.New("said")

func (c *console) handOver(ctx context.Context, login *Login) (string, error) {
	fmt.Fprintln(c.out, "Open this page, sign in to Saxo and accept (valid ten minutes):")
	address, err := login.Authorize(ctx, nil)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(c.out, "  %s\n", address)
	fmt.Fprintln(c.out, "Then paste the address Saxo sent the browser back to, or the code alone (not shown when typed):")
	typed, err := c.ask(ctx)
	if err != nil {
		return "", err
	}
	code, state := codeAndState(typed)
	return login.HandOver(ctx, code, state, "console")
}

// codeAndState gives the code, and the state when an address was pasted, from what was typed.
func codeAndState(typed string) (code string, state *string) {
	typed = pytext.Strip(typed)
	if !strings.Contains(typed, "?") && !strings.HasPrefix(typed, "http") {
		return typed, nil
	}
	query := pytext.QueryOf(typed)
	if named, is := query["state"]; is {
		state = &named
	}
	return query["code"], state
}
