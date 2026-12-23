package vault

import (
	"crypto/ecdh"
	"crypto/rand"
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

// KeysFolder is where a container finds the keys, unless WATA_KEYS_DIR names another folder: its own under own/,
// everyone's public ones under public/. They are made on the server by the install, one pair per service, and are in no
// database, no dump and no export.
const KeysFolder = "/app/keys"

// Keys are the key pairs under a folder laid out as KeysFolder.
type Keys struct{ Folder string }

// Private is this container's own private key.
func (k Keys) Private() (*ecdh.PrivateKey, error) { return privateKey(k.own()) }

// HasPrivate says whether this container has one.
func (k Keys) HasPrivate() bool { return exists(k.own()) }

func (k Keys) own() string { return filepath.Join(k.Folder, "own", privateName) }

func privateKey(path string) (*ecdh.PrivateKey, error) {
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
	private, is := key.(*ecdh.PrivateKey) // which x509 gives for X25519 alone
	if !is {
		return nil, fmt.Errorf("The key at %s is not an X25519 key", path)
	}
	return private, nil
}

// Public are every service's public key found, by role.
func (k Keys) Public() (map[string]*ecdh.PublicKey, error) {
	found := map[string]*ecdh.PublicKey{}
	for _, role := range Roles {
		path := publicPath(k.Folder, role)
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
		if !is {
			return nil, fmt.Errorf("The key at %s is not an X25519 key", path)
		}
		found[role] = public
	}
	return found, nil
}

// For gives the public keys of the services named, by role, and those of them that have none, in the order given.
func (k Keys) For(roles []string) (found map[string]*ecdh.PublicKey, missing []string, err error) {
	all, err := k.Public()
	if err != nil {
		return nil, nil, err
	}
	found = map[string]*ecdh.PublicKey{}
	for _, role := range roles {
		if key, there := all[role]; there {
			found[role] = key
		} else {
			missing = append(missing, role)
		}
	}
	return found, missing, nil
}

// MakeKeys makes, on the server, the key pair of each service that has none yet, and gives the services it made one for,
// in the order given: <root>/<role>/private.key, which that service's container alone is given, as own/, and
// <root>/public/<role>.pub, which every one is.
//
// A key is never replaced: the credentials sealed for it would no longer open. A public half that is lost is made again
// from its private one.
func MakeKeys(root string, roles []string) (made []string, err error) {
	if err := makeFolder(filepath.Join(root, "public")); err != nil {
		return nil, err
	}
	for _, role := range roles {
		path, public := filepath.Join(root, role, privateName), publicPath(root, role)
		if exists(path) {
			if exists(public) {
				continue
			}
			private, err := privateKey(path)
			if err == nil {
				err = writePublic(public, private.PublicKey())
			}
			if err != nil {
				return made, err
			}
			continue
		}
		if err := makeFolder(filepath.Dir(path)); err != nil {
			return made, err
		}
		private, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return made, err
		}
		if err := writePrivate(path, private); err != nil {
			return made, err
		}
		if err := writePublic(public, private.PublicKey()); err != nil {
			return made, err
		}
		made = append(made, role)
	}
	return made, nil
}

const privateName = "private.key"

func publicPath(folder, role string) string { return filepath.Join(folder, "public", role+".pub") }

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// makeFolder makes a folder that its owner alone enters, unless it is there.
func makeFolder(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0o700); !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

func writePrivate(path string, key *ecdh.PrivateKey) error {
	content, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	return writePEM(path, "PRIVATE KEY", content, 0o600)
}

func writePublic(path string, key *ecdh.PublicKey) error {
	content, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return err
	}
	return writePEM(path, "PUBLIC KEY", content, 0o644)
}

// writePEM writes a key once: a file that is there is never opened for writing.
func writePEM(path, kind string, content []byte, mode fs.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	err = pem.Encode(file, &pem.Block{Type: kind, Bytes: content})
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Chmod(path, mode) // whatever the umask took off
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
