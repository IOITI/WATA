package migrate

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/vault"
)

// lookAgain is how long is left between two looks at a lock another holds.
const lookAgain = 100 * time.Millisecond

func sleep(ctx context.Context) error {
	timer := time.NewTimer(lookAgain)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// exportSaxo writes the tokens of the row back to their file, encrypted as before with the secret of the app they were
// obtained with: for going back to a version that read it, run in a container that reads them.
func exportSaxo(ctx context.Context, out, wrong io.Writer) error {
	s, err := read(out, wrong)
	if err != nil {
		return err
	}
	db, err := s.database()
	if err != nil {
		return err
	}
	defer db.Close()
	role := os.Getenv("WATA_APP_ROLE")
	reader := program.Credentials(role, db, s.config, s.log)
	credentials := reader.ReadWaiting(ctx, 0)
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.path("authentication.persistant.token_path")
	if err != nil {
		return err
	}
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return err
	}
	if exists(path) || !reader.Keys.HasPrivate() {
		if err := s.fileReady(folder); err != nil {
			return err
		}
		s.say("The token file is there already: the services read it.")
		return nil
	}
	// The app the services log in with, as they read it: the one these tokens belong to.
	stored := credentials.Value("saxo." + s.environment() + ".app")
	former := s.config.Section("authentication.saxo.app_config_object")
	of := func(part, formerly string) any {
		if value := stored.Get(part); pyjson.Truthy(value) {
			return value
		}
		return former.Get(formerly)
	}
	key, secret := of("app_key", "AppKey"), of("app_secret", "AppSecret")
	if !pyjson.Truthy(secret) {
		s.say("No Saxo app to encrypt the token file with: set it in the admin's Credentials first.")
		return silent(1)
	}
	held, err := login.New(s.config, login.Options{Role: role, Credentials: credentials, Keys: reader.Keys, Rows: db, Log: s.log})
	if err != nil {
		return err
	}
	nothing := false
	err = held.WithTokens(ctx, func(tokens *pyjson.Object) error {
		if tokens == nil {
			nothing = true
			return nil
		}
		return write(path, pytext.Str(secret), tokens)
	})
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", postgres.Kind(err), err)
	case nothing:
		s.say("No Saxo tokens in PostgreSQL to write back.")
		return silent(1)
	}
	s.say("Saxo's tokens written back to %s: a version of before reads them. Stop the services of this one first.", path)
	if !pyjson.Equal(former.Get("AppKey"), key) || !pyjson.Equal(former.Get("AppSecret"), secret) {
		s.say("config.json does not hold the app these tokens belong to (purged, or another app set since): a version " +
			"of before reads its app there. Put that app's AppKey and AppSecret back in " +
			"authentication.saxo.app_config_object (Saxo's developer portal shows them) before starting it.")
	}
	return nil
}

// fileReady is what the login by file does before anything else: it takes config.json's app secret, and makes the salt
// that is missing. After the purge there is no such secret, and the export fails here.
func (s *server) fileReady(folder string) error {
	app := s.config.Section("authentication.saxo.app_config_object")
	if !app.Has("AppSecret") {
		return errors.New("KeyError: 'AppSecret'")
	}
	saltPath := filepath.Join(folder, ".key_salt")
	if exists(saltPath) {
		return nil
	}
	if err := makeSalt(saltPath, 0o600); err != nil {
		return err
	}
	return os.Chmod(saltPath, 0o600)
}

func makeSalt(path string, mode os.FileMode) error {
	salt := make([]byte, 16)
	rand.Read(salt)
	return os.WriteFile(path, salt, mode)
}

// write writes the token file: aside, then renamed, so that no service reads it half-written.
func write(path, secret string, tokens *pyjson.Object) error {
	saltPath := filepath.Join(filepath.Dir(path), ".key_salt")
	if !exists(saltPath) { // the purge removed it
		if err := makeSalt(saltPath, 0o666); err != nil { // as Python makes it
			return err
		}
	}
	salt, err := os.ReadFile(saltPath)
	if err != nil {
		return err
	}
	key, err := vault.FileKey(secret, salt)
	if err != nil {
		return err
	}
	text, err := pyjson.Marshal(tokens, pyjson.Style{})
	if err != nil {
		return err
	}
	encrypted, err := vault.SealFile(key, string(text))
	if err != nil {
		return err
	}
	beside := path + ".tmp"
	if err := os.WriteFile(beside, []byte(encrypted), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(beside, 0o600); err != nil {
		return err
	}
	return os.Rename(beside, path)
}
