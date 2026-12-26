// Package link is how the servers of a cluster talk: one port, over which each proves who it is with a key of its own that
// the others hold it to. No authority signs these keys, and no name is believed.
package link

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// Key is a server's own. It never leaves it.
type Key struct {
	certificate tls.Certificate
	print       string
}

// Print is the digest of the public key: what the others know the server by, and what a person compares.
func (k Key) Print() string { return k.print }

const keyFile = "server.key"

// KeyIn gives the key kept in a folder, made the first time.
func KeyIn(folder string) (Key, error) {
	at := filepath.Join(folder, keyFile)
	text, err := os.ReadFile(at)
	if errors.Is(err, fs.ErrNotExist) {
		if err := makeKey(folder, at); err != nil {
			return Key{}, fmt.Errorf("The server's key cannot be made: %w", err)
		}
		text, err = os.ReadFile(at)
	}
	if err != nil {
		return Key{}, err
	}
	block, _ := pem.Decode(text)
	if block == nil {
		return Key{}, fmt.Errorf("%s holds no key.", at)
	}
	read, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	private, is := read.(ed25519.PrivateKey)
	if err != nil || !is {
		return Key{}, fmt.Errorf("%s holds no key that can be read.", at)
	}
	return keyOf(private)
}

func makeKey(folder, at string) error {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// Never over one that is there: the others know this server by it.
	file, err := os.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: encoded}), file.Sync(), file.Close())
}

func keyOf(private ed25519.PrivateKey) (Key, error) {
	// TLS wants a certificate around the key. Nobody reads it but for the key: neither its name nor its dates mean anything.
	about := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "wata"}, NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	made, err := x509.CreateCertificate(rand.Reader, about, about, private.Public(), private)
	if err != nil {
		return Key{}, err
	}
	read, err := x509.ParseCertificate(made)
	if err != nil {
		return Key{}, err
	}
	return Key{certificate: tls.Certificate{Certificate: [][]byte{made}, PrivateKey: private}, print: printOf(read)}, nil
}

func printOf(certificate *x509.Certificate) string {
	sum := sha256.Sum256(certificate.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}
