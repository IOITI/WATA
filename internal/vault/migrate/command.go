// Package migrate is what watavault does: the key pairs of the services made, the credentials of a server moved from
// their former places into PostgreSQL and those places cleared, and Saxo's token file written back for a return to a
// version that read it.
package migrate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/program/argparse"
	"github.com/IOITI/wata/internal/vault"
)

const (
	// rootOfKeys is where the keys are made, mounted from /app/wata/keys.
	rootOfKeys = "/keys"
	// envFile is the server's .env, mounted into the container that migrates, when WATA_ENV_FILE names no other.
	envFile = "/app/wata.env"
)

var (
	keygenParser = argparse.Parser{
		Program: "python -m src.vault",
		Usage:   "usage: python -m src.vault [-h] [--root ROOT] {keygen}\n",
		Help: `
positional arguments:
  {keygen}

options:
  -h, --help   show this help message and exit
  --root ROOT  Where the keys are kept (mounted from /app/wata/keys)
`,
		Argument: "command", Choices: []string{"keygen"},
	}
	migrateParser = argparse.Parser{
		Program: "python -m src.vault migrate",
		Usage:   "usage: python -m src.vault migrate [-h] [--dry-run] [--purge-old]\n",
		Help: `
options:
  -h, --help   show this help message and exit
  --dry-run
  --purge-old
`,
	}
)

// Command does what watavault's arguments ask, and gives the exit code: 0 once done, 1 when it could not be, 2 when it is
// not asked as it should be.
func Command(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	first := ""
	if len(arguments) > 0 {
		first = arguments[0]
	}
	var err error
	switch first {
	case "migrate":
		return move(ctx, arguments[1:], out, wrong)
	case "export-saxo":
		err = exportSaxo(ctx, out, wrong)
	default:
		root := rootOfKeys
		line := keygenParser
		line.Options = []argparse.Option{{Name: "--root", Takes: argparse.One, Set: func(v []string) error { root = v[0]; return nil }}}
		if code, ends := line.Parse(arguments, out, wrong); ends {
			return code
		}
		err = keygen(root, out)
	}
	return ended(err, wrong)
}

// ended gives the exit code of what was done, and says on one line what it could not be done for.
func ended(err error, wrong io.Writer) int {
	var said silent
	switch {
	case err == nil:
		return 0
	case errors.As(err, &said):
		return int(said)
	}
	fmt.Fprintln(wrong, (&logging.Secrets{}).Redact(err.Error()))
	return 1
}

// silent is an end whose words are said already.
type silent int

func (s silent) Error() string { return fmt.Sprintf("exit %d", int(s)) }

func keygen(root string, out io.Writer) error {
	made, err := vault.MakeKeys(root, vault.Roles)
	if err != nil {
		return err
	}
	if len(made) > 0 {
		fmt.Fprintf(out, "Keys made for: %s\n", strings.Join(made, ", "))
	} else {
		fmt.Fprintf(out, "Every service has its key already (%d).\n", len(vault.Roles))
	}
	whole, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Keep a copy of %s: without it, the credentials must be entered again.\n", whole)
	return nil
}

// server is what the commands that read a configuration are given: it, and where they say what is wrong.
type server struct {
	config *config.Config
	log    *logging.Log
	out    io.Writer
}

func read(out, wrong io.Writer) (*server, error) {
	path, set := os.LookupEnv("WATA_CONFIG_PATH")
	if !set {
		return nil, errors.New("KeyError: 'WATA_CONFIG_PATH'")
	}
	log := logging.OnTerminal(wrong, "%(message)s")
	c, err := program.LoadConfig(path, log.Logger)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", config.KindOf(err), err)
	}
	return &server{config: c, log: log, out: out}, nil
}

func (s *server) database() (*postgres.DB, error) {
	db, err := postgres.Occasional(s.config, s.log.Logger)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	return db, nil
}

func (s *server) say(format string, values ...any) { fmt.Fprintf(s.out, format+"\n", values...) }

// path is a path the configuration has to say.
func (s *server) path(of string) (string, error) {
	path, is := s.config.Value(of).(string)
	if !is {
		return "", fmt.Errorf("TypeError: %s is no path in the configuration", of)
	}
	return path, nil
}

func (s *server) environment() string {
	return cmp.Or(s.config.Text("saxo_auth.env", ""), "live")
}
