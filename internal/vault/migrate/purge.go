package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

// purgedKeys is what the purge takes out of config.json and its backups: the credentials' former places.
var purgedKeys = [][]string{
	{"telegram", "bot_token"},
	{"telegram", "chat_id"},
	{"webserver", "app_secret"},
	{"authentication", "saxo", "app_config_object", "AppKey"},
	{"authentication", "saxo", "app_config_object", "AppSecret"},
}

// envLinesToDelete are the lines of .env the credentials were kept in, which the purge leaves to the operator.
const envLinesToDelete = "CAPITAL_API_KEY, CAPITAL_IDENTIFIER, CAPITAL_PASSWORD, WATA_HEARTBEAT_URL"

// purged takes the credentials' former places out of a configuration, and says whether it had any.
func purged(configuration any) bool {
	found := false
	for _, path := range purgedKeys {
		node, _ := configuration.(*pyjson.Object)
		for _, key := range path[:len(path)-1] {
			node, _ = node.Get(key).(*pyjson.Object)
		}
		if last := path[len(path)-1]; node.Has(last) {
			node.Delete(last)
			found = true
		}
	}
	return found
}

// needed are the credentials the services cannot do without once the former places are cleared. Capital.com's login is among
// them where its lines are in .env, which the purge says to delete: a server that does not use its feed has none.
func needed(environment string, former *vault.Reader) []string {
	var names []string
	for _, one := range vault.Catalog {
		switch {
		case one.Name == vault.HeartbeatURL || one.Name == vault.AnthropicAPI || one.SignedIn:
		case one.Name == vault.CapitalLogin && former.Former(vault.CapitalLogin) == nil:
		case strings.HasPrefix(one.Name, "saxo.") && one.Name != "saxo."+environment+".app":
		default:
			names = append(names, one.Name)
		}
	}
	return names
}

func readConfiguration(path string) (any, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, fmt.Errorf("JSONDecodeError: %s: %w", path, err)
	}
	return value, nil
}

// refusal is why the services would refuse config.json once purged, "" when they would take it: checked before anything
// is written, since each of them reads the file again at its next start.
func refusal(path string) (string, error) {
	configuration, err := readConfiguration(path)
	if err != nil {
		return "", err
	}
	purged(configuration)
	content, err := pyjson.Marshal(configuration, pyjson.Style{})
	if err != nil {
		return "", err
	}
	if _, err := config.Parse(content); err != nil {
		var crash *config.Crash
		if errors.As(err, &crash) && crash.Kind == "AttributeError" {
			return "", fmt.Errorf("AttributeError: %w", err)
		}
		return err.Error(), nil
	}
	return "", nil
}

// purgeConfiguration takes the former places out of one file, which keeps its mode, and says whether it had any.
func purgeConfiguration(path string) (bool, error) {
	configuration, err := readConfiguration(path)
	if err != nil || !purged(configuration) {
		return false, err
	}
	content, err := pyjson.Marshal(configuration, pyjson.Style{Indent: 2})
	if err != nil {
		return false, err
	}
	state, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	beside := path + ".purge"
	file, err := os.OpenFile(beside, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, state.Mode().Perm()) //nolint:gosec // the file's own
	if err != nil {
		return false, err
	}
	_, err = file.Write(content)
	if err := errors.Join(err, file.Close()); err != nil {
		return false, err
	}
	return true, os.Rename(beside, path)
}

// named gives the files of a folder whose names begin so, in their order.
func named(folder, start string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), start) {
			paths = append(paths, filepath.Join(folder, entry.Name()))
		}
	}
	slices.Sort(paths)
	return paths, nil
}

func (s *server) purge(ctx context.Context, db *postgres.DB, former *vault.Reader) error {
	environment := s.environment()
	names := needed(environment, former)
	rows, err := db.SealedCredentials(ctx, names)
	if err != nil {
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	missing := slices.DeleteFunc(slices.Clone(names), func(name string) bool { _, there := rows[name]; return there })
	kept, err := db.SaxoTokensKept(ctx, environment)
	if err != nil {
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	}
	if !kept {
		missing = append(missing, "saxo."+environment+".tokens")
	}
	if len(missing) > 0 {
		s.say("Not purged: %s not in PostgreSQL yet. The services would find no credential.", strings.Join(missing, ", "))
		return silent(1)
	}
	why, err := refusal(s.config.Path)
	if err != nil {
		return err
	}
	if why != "" {
		s.say("Not purged: without its credentials, config.json would be refused by the services at their next start "+
			"(%s). Nothing was changed.", why)
		return silent(1)
	}
	return s.clear()
}

// clear takes the credentials out of their former places.
func (s *server) clear() error {
	whole, err := filepath.Abs(s.config.Path)
	if err != nil {
		return err
	}
	folder := filepath.Dir(whole)
	backups, err := named(folder, "config.json.bak-")
	if err != nil {
		return err
	}
	for _, path := range append([]string{s.config.Path}, backups...) {
		had, err := purgeConfiguration(path)
		if err != nil {
			return err
		}
		if had {
			s.say("  %s: the credentials' old places taken out", filepath.Base(path))
		}
	}
	candidates, err := named(folder, ".config.candidate-")
	if err != nil {
		return err
	}
	for _, path := range candidates {
		if err := os.Remove(path); err != nil {
			return err
		}
		s.say("  %s: removed (a save that never finished)", filepath.Base(path))
	}
	token, err := s.path("webserver.persistant.token_path")
	if err != nil {
		return err
	}
	saxo, err := s.path("authentication.persistant.token_path")
	if err != nil {
		return err
	}
	for _, path := range []string{token, filepath.Join(filepath.Dir(token), ".webserver_key_salt"),
		saxo + ".imported", filepath.Join(filepath.Dir(saxo), ".key_salt")} {
		if err := s.remove(path, ""); err != nil {
			return err
		}
	}
	mcp := s.config.Text("admin.persistant.mcp_tokens_path", "/app/var/lib/admin/mcp_tokens.json")
	for _, path := range []string{mcp, mcp + ".imported"} {
		if err := s.remove(path, " (the MCP tokens are in PostgreSQL)"); err != nil {
			return err
		}
	}
	s.say("Delete these lines of /app/wata/.env by hand, if they are there: %s", envLinesToDelete)
	return nil
}

// remove removes a file that is there, and says so.
func (s *server) remove(path, why string) error {
	if path == "" || !exists(path) {
		return nil
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	s.say("  %s: removed%s", path, why)
	return nil
}
