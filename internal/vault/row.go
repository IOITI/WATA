package vault

import (
	"fmt"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// Row is a credential as the database keeps it (package postgres): sealed, and beside it what is shown of it.
type Row struct {
	Name        string
	Sealed      *pyjson.Object // the envelope; nil where the row is read to be shown
	Public      *pyjson.Object // what PublicOf gives of the value
	Readers     []string       // the services it is sealed for
	Fingerprint string         // the last characters of its secret
	SetAt       time.Time      // the moment it is written
	SetBy       string
}

// SealRow makes the row of a credential, its value sealed for every service that reads it. It is refused while one of them
// has no public key.
//
// Whoever writes a credential needs no private key: only a reader opens what it wrote.
func SealRow(name string, value *pyjson.Object, by string, keys Keys) (Row, error) {
	credential, known := Named(name)
	if !known {
		return Row{}, fmt.Errorf("%s is not one of WATA's credentials", name)
	}
	readers, missing, err := keys.For(credential.Readers)
	if err != nil {
		return Row{}, err
	}
	if len(missing) > 0 {
		return Row{}, fmt.Errorf("No public key for %s: the keys are made by the install script (python -m src.vault keygen)", strings.Join(missing, ", "))
	}
	envelope, err := Seal(name, value, readers)
	if err != nil {
		return Row{}, err
	}
	return Row{
		Name: name, Sealed: envelope, Public: PublicOf(name, value), Readers: credential.Readers, Fingerprint: Fingerprint(name, value), SetBy: by,
	}, nil
}
