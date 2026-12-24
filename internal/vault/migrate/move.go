package migrate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program/argparse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/vault"
)

func move(ctx context.Context, arguments []string, out, wrong io.Writer) int {
	dryRun, purgeOld := false, false
	line := migrateParser
	line.Options = []argparse.Option{
		{Name: "--dry-run", Set: func([]string) error { dryRun = true; return nil }},
		{Name: "--purge-old", Set: func([]string) error { purgeOld = true; return nil }},
	}
	if code, ends := line.Parse(arguments, out, wrong); ends {
		return code
	}
	return ended(migrate(ctx, dryRun, purgeOld, out, wrong), wrong)
}

func migrate(ctx context.Context, dryRun, purgeOld bool, out, wrong io.Writer) error {
	s, err := read(out, wrong)
	if err != nil {
		return err
	}
	variables, err := readEnv(envPath())
	if err != nil {
		return err
	}
	db, err := s.database()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	former := &vault.Reader{
		Config: s.config, Secrets: s.log.Secrets, Log: s.log.Logger,
		Environment: func(name string) string { return variables[name] },
	}
	if purgeOld {
		return s.purge(ctx, db, former)
	}
	keys := vault.Keys{Folder: keysFolder()}
	public, err := keys.Public()
	if err != nil {
		return err
	}
	var missing []string
	for _, role := range vault.Roles {
		if public[role] == nil {
			missing = append(missing, role)
		}
	}
	if len(missing) > 0 && !dryRun {
		s.say("No public key for %s: run python -m src.vault keygen first", strings.Join(missing, ", "))
		return silent(1)
	}
	if dryRun {
		s.say("Dry run: nothing is written.")
	} else {
		s.say("Writing what PostgreSQL does not have yet:")
	}
	if err := s.credentials(ctx, db, former, keys, dryRun); err != nil {
		return err
	}
	return s.saxoTokens(ctx, db, keys, dryRun)
}

func envPath() string {
	if path, set := os.LookupEnv("WATA_ENV_FILE"); set {
		return path
	}
	return envFile
}

func keysFolder() string {
	if folder, set := os.LookupEnv("WATA_KEYS_DIR"); set {
		return folder
	}
	return vault.KeysFolder
}

// readEnv gives the NAME=value lines of a file: comments, blank lines and anything else left aside. Nothing of it is run.
// A file that cannot be read has none.
func readEnv(path string) (map[string]string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return map[string]string{}, nil //nolint:nilerr // a file that cannot be read has none, as Python reads it
	}
	if !utf8.Valid(content) {
		return nil, fmt.Errorf("UnicodeDecodeError: %s is not UTF-8 text", path)
	}
	return envLines(string(content)), nil
}

func envLines(text string) map[string]string {
	values := map[string]string{}
	for _, line := range pytext.SplitLines(text) {
		line = pytext.Strip(line)
		name, value, found := strings.Cut(line, "=")
		if line == "" || strings.HasPrefix(line, "#") || !found {
			continue
		}
		name = pytext.Strip(strings.TrimPrefix(pytext.Strip(name), "export "))
		value = pytext.Strip(value)
		if len(value) >= 2 && value[0] == value[len(value)-1] && (value[0] == '\'' || value[0] == '"') {
			value = value[1 : len(value)-1]
		}
		values[name] = value
	}
	return values
}

// found is a credential's value at its former place, nil when it has none, and that place.
type found struct {
	name  string
	value *pyjson.Object
	place string
}

// foundValues gives each credential's value at its former place; the internal token is made new.
func (s *server) foundValues(former *vault.Reader) []found {
	all := make([]found, 0, len(vault.Catalog))
	for _, one := range vault.Catalog {
		if one.Name == vault.InternalToken {
			all = append(all, found{one.Name, pyjson.Obj("token", vault.NewToken()), "made new"})
			continue
		}
		value := former.Former(one.Name)
		if value != nil {
			checked, err := vault.Check(one.Name, value)
			if err != nil {
				s.say("  %s: found at %s, but %s: not moved", one.Name, one.OldPlace, err)
				checked = nil
			}
			value = checked
		}
		all = append(all, found{one.Name, value, one.OldPlace})
	}
	return all
}

func (s *server) credentials(ctx context.Context, db *postgres.DB, former *vault.Reader, keys vault.Keys, dryRun bool) error {
	names := make([]string, len(vault.Catalog))
	for i, one := range vault.Catalog {
		names[i] = one.Name
	}
	rows, err := db.SealedCredentials(ctx, names)
	if err != nil {
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	for _, one := range s.foundValues(former) {
		switch _, there := rows[one.name]; {
		case there:
			s.say("  %s: in PostgreSQL already, left as it is", one.name)
		case one.value == nil && one.place == "":
			s.say("  %s: never kept elsewhere: set it from the admin's Credentials when it is wanted", one.name)
		case one.value == nil:
			s.say("  %s: none at %s: set it from the admin's Credentials", one.name, one.place)
		case dryRun:
			s.say("  %s: would be written, from %s", one.name, one.place)
		default:
			row, err := vault.SealRow(one.name, one.value, "migration", keys)
			if err != nil {
				return err
			}
			written, err := db.AddCredential(ctx, row)
			if err != nil {
				return fmt.Errorf("%s: %w", postgres.Kind(err), err)
			}
			if written {
				s.say("  %s: written, from %s", one.name, one.place)
			}
		}
	}
	return nil
}

// saxoTokens moves Saxo's token file, under the lock the services renew under, into the environment's row, and renames it.
func (s *server) saxoTokens(ctx context.Context, db *postgres.DB, keys vault.Keys, dryRun bool) error {
	environment := s.environment()
	path, err := s.path("authentication.persistant.token_path")
	if err != nil {
		return err
	}
	// The file was encrypted with the app's secret, and the salt kept beside it.
	secret, _ := s.config.Section("authentication.saxo.app_config_object").Get("AppSecret").(string)
	salt := filepath.Join(filepath.Dir(path), ".key_salt")
	readable := secret != "" && exists(salt)
	name := "saxo." + environment + ".tokens"
	if !exists(path) {
		s.say("  %s: no token file (moved in already, or never made)", name)
		return nil
	}
	_, there, err := db.SaxoLogin(ctx, environment)
	if err != nil && postgres.Kind(err) != "UndefinedTableError" {
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	switch {
	case there:
		s.say("  %s: in PostgreSQL already; the token file is left as it is", name)
		return nil
	case dryRun:
		s.say("  %s: would be moved in from %s, which is then renamed .imported", name, path)
		return nil
	case !readable:
		s.say("  %s: the token file cannot be decrypted (no app secret or salt): not moved", name)
		return nil
	}
	return locked(ctx, filepath.Join(filepath.Dir(path), ".token_refresh.lock"), func() error {
		tokens, err := s.tokensOfFile(path, salt, secret)
		if err != nil {
			return err
		}
		if !pyjson.Truthy(tokens.Get("refresh_token")) {
			s.say("  %s: the token file holds no token: not moved", name)
			return nil
		}
		readers, missing, err := keys.For(vault.SaxoReaders)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return fmt.Errorf("KeyError: %s", pytext.Repr(missing[0]))
		}
		envelope, err := vault.Seal(name, tokens, readers)
		if err != nil {
			return err
		}
		access, refresh := login.Ends(tokens)
		renewed := postgres.RenewedTokens{Sealed: envelope, AccessEndsAt: access, RefreshEndsAt: refresh, By: "migration"}
		if err := db.AddSaxoTokens(ctx, environment, renewed); err != nil {
			return fmt.Errorf("%s: %w", postgres.Kind(err), err)
		}
		if err := os.Rename(path, path+".imported"); err != nil {
			return err
		}
		s.say("  %s: moved in from %s, now %s.imported", name, path, filepath.Base(path))
		return nil
	})
}

// tokensOfFile reads the token file; nil when it holds nothing that can be read, which is said in the log.
func (s *server) tokensOfFile(path, saltPath, secret string) (*pyjson.Object, error) {
	salt, err := os.ReadFile(saltPath)
	if err != nil {
		return nil, err
	}
	key, err := vault.FileKey(secret, salt)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(content) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	log := s.log.With("logger", "src.saxo_authen.token_store")
	text, err := vault.OpenFile(key, content)
	if err != nil {
		log.Error("Error decrypting the token file: InvalidToken")
		return nil, nil //nolint:nilerr // said, and nothing is moved
	}
	value, err := pyjson.Unmarshal([]byte(text))
	if err != nil {
		log.Error("Error decrypting the token file: JSONDecodeError")
		return nil, nil //nolint:nilerr // said, and nothing is moved
	}
	tokens, _ := value.(*pyjson.Object)
	return tokens, nil
}

// locked does something while holding the lock of a file, which the services hold while they renew Saxo's tokens: a
// refresh token is used once.
func locked(ctx context.Context, path string, do func() error) error {
	lock, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666) //nolint:gosec // as the services make it
	if err != nil {
		return err
	}
	defer lock.Close() // which gives it back
	for {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return do()
		case !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR):
			return err
		}
		if err := pause.For(ctx, lookAgain); err != nil {
			return err
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
