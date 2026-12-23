// Package vault opens and seals WATA's credentials, which PostgreSQL keeps for the services that read them.
//
// A value is encrypted once, with a data key of its own (AES-256-GCM). The data key is then wrapped for each reader: an
// X25519 agreement between a key made for that wrap and the reader's public key, HKDF-SHA256 over it, AES-256-GCM
// again. Whoever writes a credential needs only the readers' public keys; only a reader's private key opens it. The
// credential's name is bound into every encryption, so that a row moved under another name opens no more, nor a wrap
// moved to another reader.
//
// Python and Go write and open the same envelopes: either may be the service that sealed what the other reads.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

const (
	envelopeFormat = 1
	algorithm      = "X25519-HKDF-SHA256-AES256GCM"
	nonceBytes     = 12
	keyBytes       = 32
)

// Why a credential cannot be opened here, for errors.Is. What the error says names what was tried, never a value.
var (
	ErrNotAReader = errors.New("the credential was not sealed for this service")
	ErrUnreadable = errors.New("the envelope is not one WATA made, was changed, or is opened with another key")
)

// problem says one of them in words of its own.
type problem struct {
	words string
	kind  error
}

func (p *problem) Error() string { return p.words }
func (p *problem) Unwrap() error { return p.kind }

func unreadable(format string, arguments ...any) error {
	return &problem{fmt.Sprintf(format, arguments...), ErrUnreadable}
}

// bound is what every encryption of a credential is bound to: its name, and the reader for a wrap.
func bound(name, role string) []byte {
	said := fmt.Sprintf("wata-credential/%d/%s", envelopeFormat, name)
	if role != "" {
		said += "/" + role
	}
	return []byte(said)
}

func wrapKey(shared, wrapPublic, readerPublic []byte, name, role string) ([]byte, error) {
	return hkdf.Key(sha256.New, shared, slices.Concat(wrapPublic, readerPublic), string(bound(name, role)), keyBytes)
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func encrypt(key, plain, data []byte) (nonce, sealed string, err error) {
	aead, err := gcm(key)
	if err != nil {
		return "", "", err
	}
	drawn := make([]byte, nonceBytes)
	rand.Read(drawn) // never fails: the program ends if the system has no randomness
	return base64.StdEncoding.EncodeToString(drawn), base64.StdEncoding.EncodeToString(aead.Seal(nil, drawn, plain, data)), nil
}

// Seal seals a value, anything JSON holds, for its readers, by role: the envelope kept in the database.
func Seal(name string, value any, readers map[string]*ecdh.PublicKey) (*pyjson.Object, error) {
	if len(readers) == 0 {
		return nil, fmt.Errorf("%s would be sealed for no service", name)
	}
	plain, err := pyjson.Marshal(value, pyjson.Style{Compact: true, SortKeys: true})
	if err != nil {
		return nil, err
	}
	dataKey := make([]byte, keyBytes)
	rand.Read(dataKey)
	wraps := &pyjson.Object{}
	for _, role := range slices.Sorted(maps.Keys(readers)) {
		reader := readers[role]
		private, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		shared, err := private.ECDH(reader)
		if err != nil {
			return nil, err
		}
		public := private.PublicKey().Bytes()
		key, err := wrapKey(shared, public, reader.Bytes(), name, role)
		if err != nil {
			return nil, err
		}
		nonce, wrapped, err := encrypt(key, dataKey, bound(name, role))
		if err != nil {
			return nil, err
		}
		wraps.Set(role, pyjson.Obj("epk", base64.StdEncoding.EncodeToString(public), "nonce", nonce, "key", wrapped))
	}
	nonce, data, err := encrypt(dataKey, plain, bound(name, ""))
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("format", envelopeFormat, "alg", algorithm, "nonce", nonce, "data", data, "readers", wraps), nil
}

// ReadersOf are the services an envelope was sealed for, in order.
func ReadersOf(envelope *pyjson.Object) []string {
	readers, _ := envelope.Get("readers").(*pyjson.Object)
	return slices.Sorted(readers.Keys())
}

func field(of *pyjson.Object, key string) ([]byte, error) {
	text, is := of.Get(key).(string)
	if !is {
		return nil, unreadable("a field of the envelope is not text")
	}
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil || strings.ContainsAny(text, "\r\n") { // the ends of a line, which Go passes over and Python refuses
		return nil, unreadable("a field of the envelope is not base64")
	}
	return raw, nil
}

// Open gives the value of a credential, opened by a service with its private key.
func Open(name string, envelope *pyjson.Object, role string, private *ecdh.PrivateKey) (any, error) {
	if format, _ := pyjson.Number(envelope.Get("format")); format != envelopeFormat || envelope.Get("alg") != algorithm {
		return nil, unreadable("%s is not sealed as this version of WATA seals", name)
	}
	readers, _ := envelope.Get("readers").(*pyjson.Object)
	wrap, is := readers.Get(role).(*pyjson.Object)
	if !is {
		return nil, &problem{fmt.Sprintf("%s is not sealed for the %s service", name, role), ErrNotAReader}
	}
	plain, err := unwrap(name, envelope, wrap, role, private)
	if err != nil {
		var said *problem
		if errors.As(err, &said) {
			return nil, err
		}
		return nil, unreadable("%s cannot be opened by the %s service's key (%v)", name, role, err)
	}
	value, err := pyjson.Unmarshal(plain)
	if err != nil {
		return nil, unreadable("%s opened to something that is not JSON", name)
	}
	return value, nil
}

// The two ways an envelope does not open, by the names Python gives them.
var (
	errInvalidTag = errors.New("InvalidTag")
	errValue      = errors.New("ValueError")
)

func unwrap(name string, envelope, wrap *pyjson.Object, role string, private *ecdh.PrivateKey) ([]byte, error) {
	wrapPublic, err := field(wrap, "epk")
	if err != nil {
		return nil, err
	}
	public, err := ecdh.X25519().NewPublicKey(wrapPublic)
	if err != nil {
		return nil, errValue
	}
	shared, err := private.ECDH(public)
	if err != nil {
		return nil, errValue
	}
	key, err := wrapKey(shared, wrapPublic, private.PublicKey().Bytes(), name, role)
	if err != nil {
		return nil, err
	}
	dataKey, err := decrypt(key, wrap, "key", bound(name, role))
	if err != nil {
		return nil, err
	}
	return decrypt(dataKey, envelope, "data", bound(name, ""))
}

func decrypt(key []byte, from *pyjson.Object, name string, data []byte) ([]byte, error) {
	nonce, err := field(from, "nonce")
	if err != nil {
		return nil, err
	}
	sealed, err := field(from, name)
	if err != nil {
		return nil, err
	}
	aead, err := gcm(key)
	if err != nil || len(nonce) != aead.NonceSize() {
		return nil, errValue
	}
	plain, err := aead.Open(nil, nonce, sealed, data)
	if err != nil {
		return nil, errInvalidTag
	}
	return plain, nil
}
