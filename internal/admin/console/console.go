// Package console is what the operator does to the console from the server: its password, its second factor, and the
// tokens of Claude's MCP endpoint. wataadminpasswd, wataadmintotp and watamcptoken.
package console

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/admin/mcptokens"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/program/argparse"
	"github.com/IOITI/wata/internal/program/terminal"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// How the command's lines of log are written, and under which name its own are.
	logFormat = "%(levelname)s:%(name)s:%(message)s"
	loggedAs  = "__main__"
)

var parser = argparse.Parser{
	Program: "python -m src.admin.cli",
	Usage: `usage: python -m src.admin.cli [-h] [--set-password] [--enable-totp]
                               [--disable-totp]
                               [--mcp-token ACTION [ACTION ...]] [--days DAYS]
`,
	Help: `
WATA Admin CLI

options:
  -h, --help            show this help message and exit
  --set-password        Set the password of the admin interface
  --enable-totp         Require a one-time code from an authenticator app at
                        login (replaces the secret if already enabled)
  --disable-totp        Stop requiring a one-time code at login
  --mcp-token ACTION [ACTION ...]
                        Tokens of the MCP endpoint for Claude: 'create NAME',
                        'list' or 'revoke NAME'
  --days DAYS           How long a token made by --mcp-token create lasts
                        (default 90)
`,
}

// asked is what the line asks for.
type asked struct {
	setPassword, enableTOTP, disableTOTP bool
	mcpToken                             []string
	days                                 int
}

type console struct {
	out, wrong io.Writer
	log        *logging.Log
	ask        func(context.Context) (string, error)
}

// ended is an end whose words are said already.
type ended int

func (e ended) Error() string { return fmt.Sprintf("exit %d", int(e)) }

// Command does what the arguments ask, in the console's container, and gives the exit code.
func Command(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	c := &console{
		out: out, wrong: wrong, log: logging.Console(wrong, logFormat, slog.LevelInfo),
		ask: terminal.New(wrong).Secret,
	}
	return c.run(ctx, arguments)
}

func (c *console) run(ctx context.Context, arguments []string) int {
	line := parser
	var want asked
	line.Options = options(&want)
	if code, ends := line.Parse(arguments, c.out, c.wrong); ends {
		return code
	}
	log := logging.Named(c.log.Logger, loggedAs)
	path := os.Getenv("WATA_CONFIG_PATH")
	if path == "" {
		log.Error("WATA_CONFIG_PATH environment variable is not set")
		return 1
	}
	err := c.do(ctx, path, want)
	var code ended
	switch {
	case err == nil:
		return 0
	case errors.As(err, &code):
		return int(code)
	case ctx.Err() != nil:
		fmt.Fprintln(c.out, "\nOperation cancelled by user")
	case errors.Is(err, terminal.ErrEnd):
		log.Error("Error: ")
	default:
		log.Error(fmt.Sprintf("Error: %s", err))
	}
	return 1
}

// options are what the line may say, and want is what it says: the days of a token unless another number is given.
func options(want *asked) []argparse.Option {
	want.days = mcptokens.DefaultDays
	set := func(flag *bool) func([]string) error {
		return func([]string) error { *flag = true; return nil }
	}
	return []argparse.Option{
		{Name: "--set-password", Set: set(&want.setPassword)},
		{Name: "--enable-totp", Set: set(&want.enableTOTP)},
		{Name: "--disable-totp", Set: set(&want.disableTOTP)},
		{Name: "--mcp-token", Takes: argparse.Several, Set: func(v []string) error { want.mcpToken = v; return nil }},
		{Name: "--days", Takes: argparse.One, Type: "int", Set: func(v []string) (err error) { want.days, err = whole(v[0]); return err }},
	}
}

// whole reads a whole number as Python's int does: spaces around it, a sign, underscores between its digits. One too
// large to hold is the largest there is.
func whole(text string) (int, error) {
	digits := strings.TrimFunc(text, unicode.IsSpace) // not the four separators, which int() refuses
	sign := ""
	if digits != "" && (digits[0] == '+' || digits[0] == '-') {
		sign, digits = digits[:1], digits[1:]
	}
	if strings.HasPrefix(digits, "_") || strings.HasSuffix(digits, "_") || strings.Contains(digits, "__") ||
		strings.ContainsFunc(digits, func(r rune) bool { return r != '_' && (r < '0' || r > '9') }) {
		return 0, strconv.ErrSyntax
	}
	n, err := strconv.Atoi(sign + strings.ReplaceAll(digits, "_", ""))
	if errors.Is(err, strconv.ErrRange) {
		err = nil
	}
	return n, err
}

func (c *console) do(ctx context.Context, path string, want asked) error {
	settings, err := program.LoadConfig(path, c.log.Logger)
	if err != nil {
		return err
	}
	own, err := admin.SettingsFrom(settings)
	if err != nil {
		return err
	}
	credentials := operator.NewCredentials(own.Password, logging.Named(c.log.Logger, "src.admin.auth"))
	switch {
	case len(want.mcpToken) > 0:
		db, err := postgres.Occasional(settings, c.log.Logger)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Ping(ctx); err != nil {
			return err
		}
		return c.tokens(ctx, db, own, want.mcpToken, want.days)
	case want.setPassword:
		return c.setPassword(ctx, credentials)
	case want.enableTOTP:
		return c.enableTOTP(credentials)
	case want.disableTOTP:
		if err := credentials.DisableSecondFactor(); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "One-time codes are no longer required at login. Open sessions are closed.")
	default:
		set, required := "not set", "not required"
		if credentials.Configured() {
			set = "set"
		}
		if credentials.SecondFactor() {
			required = "required"
		}
		fmt.Fprintf(c.out, "Admin password: %s\n", set)
		fmt.Fprintf(c.out, "One-time codes at login: %s\n", required)
		fmt.Fprintln(c.out, "Use --set-password, --enable-totp or --disable-totp to change them.")
	}
	return nil
}

// refused says on the output why something asked is not done.
func (c *console) refused(said any) error {
	fmt.Fprintf(c.out, "Error: %v\n", said)
	return ended(1)
}

// unless is refused, but for what the system said, which goes to the log as Python's does.
func (c *console) unless(err error) error {
	if kind, said := pytext.OSErrorKind(err); kind != "" {
		return errors.New(said)
	}
	return c.refused(err)
}

func (c *console) setPassword(ctx context.Context, credentials *operator.Credentials) error {
	fmt.Fprintf(c.out, "New admin password (at least %d characters, will not be shown in terminal):\n", operator.ShortestPassword)
	password, err := c.ask(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.out, "Repeat the password:")
	again, err := c.ask(ctx)
	if err != nil {
		return err
	}
	if password != again {
		return c.refused("The two passwords do not match")
	}
	if err := credentials.SetPassword(password); err != nil {
		return c.unless(err)
	}
	fmt.Fprintln(c.out, "Admin password set. Sessions opened with the previous password are closed.")
	return nil
}

func (c *console) enableTOTP(credentials *operator.Credentials) error {
	secret, err := credentials.EnableSecondFactor()
	if err != nil {
		return c.unless(err)
	}
	fmt.Fprintln(c.out, "One-time codes are now required at login, after the password.")
	fmt.Fprintln(c.out, "Add this account to an authenticator app, by typing the key or with the address below:")
	fmt.Fprintf(c.out, "  Key:     %s\n", secret)
	fmt.Fprintf(c.out, "  Address: %s\n", operator.CodeAddress(secret))
	fmt.Fprintln(c.out, "Keep the key somewhere safe: without the app, --disable-totp on the server is the way back in.")
	fmt.Fprintln(c.out, "Open sessions are closed.")
	return nil
}

// tokens makes, lists or revokes the tokens of the MCP endpoint. A token is shown once, here, and never again.
func (c *console) tokens(ctx context.Context, rows mcptokens.Rows, own *admin.Settings, words []string, days int) error {
	store := mcptokens.New(rows, own.FormerTokens, logging.Named(c.log.Logger, "src.admin.mcp_token_store"))
	defer store.Close()
	store.Refresh(ctx)
	trail := &operator.Trail{
		Path: filepath.Join(own.Logs, "wata-admin", "audit.jsonl"), Log: logging.Named(c.log.Logger, "src.admin.audit"),
	}
	action, names := words[0], words[1:]
	switch {
	case action == "create" && len(names) == 1:
		token, entry, err := store.Create(ctx, names[0], days)
		if err != nil {
			return c.tokenError(err)
		}
		name, id, until := pytext.Str(entry.Get("name")), pytext.Str(entry.Get("id")), pytext.Str(entry.Get("expires_at"))
		trail.Keep("console", "MCP token created", fmt.Sprintf("%s (%s), until %s", name, id, until))
		fmt.Fprintf(c.out, "Token %s (%s), valid until %s:\n", name, id, until)
		fmt.Fprintf(c.out, "  %s\n", token)
		fmt.Fprintln(c.out, "It is shown this once: keep it in the Mac's Keychain (README, 'Claude on the server').")
		if !own.EndpointOn {
			fmt.Fprintln(c.out, "The endpoint is off: it answers once admin.mcp_enabled is true in config.json and the admin restarted.")
		}
	case action == "revoke" && len(names) == 1:
		entries, err := store.Revoke(ctx, names[0])
		if err != nil {
			return c.tokenError(err)
		}
		for _, entry := range entries {
			name, id := pytext.Str(entry.Get("name")), pytext.Str(entry.Get("id"))
			trail.Keep("console", "MCP token revoked", fmt.Sprintf("%s (%s)", name, id))
			fmt.Fprintf(c.out, "Token %s (%s) revoked: it no longer opens the endpoint.\n", name, id)
		}
	case action == "list" && len(names) == 0:
		listed := store.Entries()
		if !store.Readable() {
			fmt.Fprintln(c.out, "The tokens cannot be read from PostgreSQL: no token is accepted.")
		}
		for _, entry := range listed {
			said := func(key string) string { return pytext.Str(entry.Get(key)) }
			fmt.Fprintf(c.out, "%-20s %s  %-8s created %s  expires %s\n",
				said("name"), said("id"), said("state"), said("created_at"), said("expires_at"))
		}
		if len(listed) == 0 {
			fmt.Fprintln(c.out, "No token yet: --mcp-token create NAME")
		}
		on := "off"
		if own.EndpointOn {
			on = "on"
		}
		fmt.Fprintf(c.out, "The endpoint is %s (admin.mcp_enabled).\n", on)
	default:
		fmt.Fprintln(c.out, "Use --mcp-token create NAME [--days N], --mcp-token list or --mcp-token revoke NAME")
		return ended(2)
	}
	return nil
}

// tokenError says a refusal of the tokens on the output; what else went wrong goes to the log.
func (c *console) tokenError(err error) error {
	if refuse.Is(err, refuse.NotPossible) {
		return c.refused(err)
	}
	return err
}
