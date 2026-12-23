package vault

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func content(t *testing.T, path string) string {
	t.Helper()
	read, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(read)
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	found, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return found.Mode().Perm()
}

func TestAKeysFilesArePythons(t *testing.T) {
	type question struct {
		Raw     string   `json:"raw"`
		Private string   `json:"private"` // without its first and last lines, which ends gives
		Public  string   `json:"public"`
		Ends    []string `json:"ends"`
	}
	reference.Each(t, "keyfiles", func(c question) error {
		raw, err := hex.DecodeString(c.Raw)
		if err != nil {
			return err
		}
		key, err := ecdh.X25519().NewPrivateKey(raw)
		if err != nil {
			return err
		}
		folder := t.TempDir()
		private, public := filepath.Join(folder, "private"), filepath.Join(folder, "public")
		if err := writePrivate(private, key); err != nil {
			return err
		}
		if err := writePublic(public, key.PublicKey()); err != nil {
			return err
		}
		if got, want := strings.ReplaceAll(content(t, private), "PRIVATE KEY", "KIND"), c.Ends[0]+c.Private+c.Ends[1]; got != want {
			return reference.Different("the private half of "+c.Raw, got, want)
		}
		if got := content(t, public); got != c.Public {
			return reference.Different("the public half of "+c.Raw, got, c.Public)
		}
		return nil
	})
}

func TestAKeysFoldersAndFilesAreItsOwners(t *testing.T) {
	// Whatever the shell that installs takes off: its owner alone enters, and every container reads the public halves.
	for _, off := range []int{0, 0o022, 0o077} {
		before := syscall.Umask(off)
		root := filepath.Join(t.TempDir(), "keys")
		_, err := MakeKeys(root, []string{"trader"})
		syscall.Umask(before)
		if err != nil {
			t.Fatal(err)
		}
		for path, want := range map[string]os.FileMode{
			"public": 0o700, "trader": 0o700, "trader/private.key": 0o600, "public/trader.pub": 0o644,
		} {
			if got := mode(t, filepath.Join(root, path)); got != want {
				t.Errorf("umask %03o: %s is %o, not %o", off, path, got, want)
			}
		}
	}
}

func TestAKeysFileIsWrittenOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.key")
	if err := os.WriteFile(path, []byte("the key credentials are sealed for"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writePEM(path, "PRIVATE KEY", []byte("another"), 0o600); !errors.Is(err, fs.ErrExist) {
		t.Errorf("written over: %v", err)
	}
	if left := content(t, path); left != "the key credentials are sealed for" {
		t.Errorf("the file now holds %q", left)
	}
}

func TestAServersKeysAreMadeOnce(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app", "keys")
	if made, err := MakeKeys(root, []string{"trader", "admin"}); err != nil || !slices.Equal(made, []string{"trader", "admin"}) {
		t.Fatal(made, err)
	}
	files := func() map[string]string {
		held := map[string]string{}
		for _, role := range []string{"trader", "admin"} {
			for _, path := range []string{filepath.Join(root, role, "private.key"), filepath.Join(root, "public", role+".pub")} {
				held[path] = content(t, path)
			}
		}
		return held
	}
	first := files()

	// A public half that is lost is made again, the same, and nothing else moves.
	if err := os.Remove(filepath.Join(root, "public", "admin.pub")); err != nil {
		t.Fatal(err)
	}
	made, err := MakeKeys(root, Roles)
	if err != nil || slices.Contains(made, "trader") || slices.Contains(made, "admin") || len(made) != len(Roles)-2 {
		t.Fatal(made, err)
	}
	for path, before := range first {
		if after := content(t, path); after != before {
			t.Errorf("%s was replaced", path)
		}
	}
	if made, err := MakeKeys(root, Roles); err != nil || len(made) != 0 {
		t.Errorf("made again: %v, %v", made, err)
	}
	keys := Keys{Folder: root}
	found, missing, err := keys.For(Roles)
	if err != nil || len(found) != len(Roles) || len(missing) != 0 {
		t.Errorf("found %d, missing %v, %v", len(found), missing, err)
	}
	if keys.HasPrivate() {
		t.Error("the server's folder is a container's")
	}
	if err := os.Symlink(filepath.Join(root, "admin"), filepath.Join(root, "own")); err != nil {
		t.Fatal(err)
	}
	if private, err := keys.Private(); err != nil || !keys.HasPrivate() || !private.PublicKey().Equal(found["admin"]) {
		t.Errorf("the admin's own: %v", err)
	}

	// A private key whose public half is lost, and that cannot be read, stops there.
	if err := os.WriteFile(filepath.Join(root, "trader", "private.key"), []byte("no key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "public", "trader.pub")); err != nil {
		t.Fatal(err)
	}
	if _, err := MakeKeys(root, Roles); err == nil || !strings.HasSuffix(err.Error(), "trader/private.key cannot be read (ValueError)") {
		t.Errorf("a key that is none: %v", err)
	}
}

func TestAKeyOfAnotherKindIsNone(t *testing.T) {
	signs, verifies, err := func() (any, any, error) {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		return private, public, err
	}()
	if err != nil {
		t.Fatal(err)
	}
	other, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, key := range map[string][2]any{"ed25519": {signs, verifies}, "p-256": {other, other.PublicKey()}} {
		folder := t.TempDir()
		for _, under := range []string{"own", "public"} {
			if err := os.Mkdir(filepath.Join(folder, under), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		private, err := x509.MarshalPKCS8PrivateKey(key[0])
		if err != nil {
			t.Fatal(err)
		}
		public, err := x509.MarshalPKIXPublicKey(key[1])
		if err != nil {
			t.Fatal(err)
		}
		own, everyones := filepath.Join(folder, "own", "private.key"), filepath.Join(folder, "public", "trader.pub")
		if err := writePEM(own, "PRIVATE KEY", private, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writePEM(everyones, "PUBLIC KEY", public, 0o644); err != nil {
			t.Fatal(err)
		}
		keys := Keys{Folder: folder}
		if _, err := keys.Private(); err == nil || err.Error() != "The key at "+own+" is not an X25519 key" {
			t.Errorf("%s, its own: %v", name, err)
		}
		if _, _, err := keys.For([]string{"trader"}); err == nil || err.Error() != "The key at "+everyones+" is not an X25519 key" {
			t.Errorf("%s, everyone's: %v", name, err)
		}
	}
}

func TestACredentialIsNotSealedWithoutItsReadersKeys(t *testing.T) {
	root := t.TempDir()
	if _, err := MakeKeys(root, []string{"trader"}); err != nil {
		t.Fatal(err)
	}
	keys, value := Keys{Folder: root}, pyjson.Obj("app_key", "a key", "app_secret", "a secret")
	if _, err := SealRow(SaxoLiveApp, value, "console", keys); err == nil || err.Error() != "No public key for position_monitor, "+
		"watchlist_manager, price_recorder: the keys are made by the install script (python -m src.vault keygen)" {
		t.Errorf("sealed for one of its readers: %v", err)
	}
	if _, err := MakeKeys(root, Roles); err != nil {
		t.Fatal(err)
	}
	row, err := SealRow(SaxoLiveApp, value, "console", keys)
	if err != nil {
		t.Fatal(err)
	}
	credential, _ := Named(SaxoLiveApp)
	if !slices.Equal(ReadersOf(row.Sealed), slices.Sorted(slices.Values(credential.Readers))) ||
		!slices.Equal(row.Readers, credential.Readers) || row.SetBy != "console" || row.Name != SaxoLiveApp {
		t.Errorf("the row: %+v", row)
	}
	if _, err := SealRow("no.such", value, "", keys); err == nil {
		t.Error("a credential WATA does not have was sealed")
	}
}
