package vault

import (
	"crypto/ecdh"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Roles are the services that read a credential, by their WATA_APP_ROLE. The control service reads none.
var Roles = []string{
	"web_server", "trader", "position_monitor", "scheduler", "telegram", "watchlist_manager", "admin",
	"price_recorder", "capital_feed", "ta_engine",
}

// KeysFolder is where a container finds the keys: its own under own/, everyone's public ones under public/. They are
// made on the server by the install, one pair per service, and are in no database, no dump and no export.
const KeysFolder = "/app/keys"

// Keys are the key pairs under a folder laid out as KeysFolder.
type Keys struct{ Folder string }

// Private is this container's own private key.
func (k Keys) Private() (*ecdh.PrivateKey, error) {
	path := filepath.Join(k.Folder, "own", "private.key")
	block, err := readPEM(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("No private key at %s: the keys are made by the install script (python -m src.vault keygen)", path)
	}
	if err != nil {
		return nil, fmt.Errorf("The private key at %s cannot be read (%s)", path, kindOf(err))
	}
	key, err := x509.ParsePKCS8PrivateKey(block)
	if err != nil {
		return nil, fmt.Errorf("The private key at %s cannot be read (ValueError)", path)
	}
	private, is := key.(*ecdh.PrivateKey)
	if !is || private.Curve() != ecdh.X25519() {
		return nil, fmt.Errorf("The key at %s is not an X25519 key", path)
	}
	return private, nil
}

// Public are every service's public key found, by role.
func (k Keys) Public() (map[string]*ecdh.PublicKey, error) {
	found := map[string]*ecdh.PublicKey{}
	for _, role := range Roles {
		path := filepath.Join(k.Folder, "public", role+".pub")
		block, err := readPEM(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("The public key at %s cannot be read (%s)", path, kindOf(err))
		}
		key, err := x509.ParsePKIXPublicKey(block)
		if err != nil {
			return nil, fmt.Errorf("The public key at %s cannot be read (ValueError)", path)
		}
		public, is := key.(*ecdh.PublicKey)
		if !is || public.Curve() != ecdh.X25519() {
			return nil, fmt.Errorf("The key at %s is not an X25519 key", path)
		}
		found[role] = public
	}
	return found, nil
}

var errNoPEM = errors.New("no PEM block")

func readPEM(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(content)
	if block == nil {
		return nil, errNoPEM
	}
	return block.Bytes, nil
}

// kindOf names a failure to read as Python names its exception.
func kindOf(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "PermissionError"
	case errors.Is(err, errNoPEM):
		return "ValueError"
	}
	return "OSError"
}
