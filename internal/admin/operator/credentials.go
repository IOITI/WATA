package operator

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // what authenticator apps make their codes with
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// ShortestPassword is in characters.
	ShortestPassword = 12

	// How hard a password is to try: N, r and p of scrypt.
	hardness, blocks, parallel, keyLength = 1 << 14, 8, 1, 32

	// The one-time codes of authenticator apps (RFC 6238). One of the period before or after is taken, for a clock that is
	// slightly off.
	codePeriod, codeLength, codeWindow = 30, 6, 1
)

// Credentials are the operator's password, kept as a salted scrypt hash in a file that root alone reads, and the secret
// of the second factor, which is optional.
type Credentials struct {
	path string
	log  *slog.Logger

	mu       sync.Mutex
	lastCode int64 // the period of the last one-time code taken: none is taken twice
}

// NewCredentials are those of a file, which need not be there yet.
func NewCredentials(path string, log *slog.Logger) *Credentials {
	return &Credentials{path: path, log: log, lastCode: -1}
}

// Configured says whether a password was ever set.
func (c *Credentials) Configured() bool {
	_, err := os.Stat(c.path)
	return err == nil
}

// Version changes whenever the password does, which closes the sessions opened with the one before; 0 without a file.
func (c *Credentials) Version() int64 {
	file, err := os.Stat(c.path)
	if err != nil {
		return 0
	}
	return file.ModTime().UnixNano()
}

func (c *Credentials) read() *pyjson.Object {
	content, err := os.ReadFile(c.path)
	if err != nil {
		return nil
	}
	value, _ := pyjson.Unmarshal(content)
	record, _ := value.(*pyjson.Object)
	return record
}

func (c *Credentials) write(record *pyjson.Object) error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil { //nolint:gosec // the admin's own folder
		return err
	}
	written := c.path + ".tmp"
	// Of root alone from the start: it is never read by another, not even as it is written.
	if err := os.WriteFile(written, pyjson.MustMarshal(record, pyjson.Style{}), 0o600); err != nil {
		return err
	}
	return os.Rename(written, c.path)
}

// SetPassword replaces the password, whose second factor stays as it is.
func (c *Credentials) SetPassword(password string) error {
	if pytext.Len(password) < ShortestPassword {
		return fmt.Errorf("Password must be at least %d characters long", ShortestPassword)
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key, err := scrypt(password, salt, hardness, blocks, parallel, keyLength)
	if err != nil {
		return err
	}
	record := pyjson.Obj(
		"algorithm", "scrypt", "n", hardness, "r", blocks, "p", parallel, "salt", hex.EncodeToString(salt), "hash", hex.EncodeToString(key),
	)
	if secret := c.secret(); secret != "" {
		record.Set("totp_secret", secret)
	}
	if err := c.write(record); err != nil {
		return err
	}
	c.log.Info("Admin password updated")
	return nil
}

// Verify says whether a password is the operator's. It takes its time on purpose.
func (c *Credentials) Verify(password string) bool {
	kept, err := recordOf(c.read())
	if err == nil {
		var key []byte
		if key, err = scrypt(password, kept.salt, kept.n, kept.r, kept.p, keyLength); err == nil {
			return subtle.ConstantTimeCompare(key, kept.hash) == 1
		}
	}
	c.log.Error("Unable to read the admin credentials file: " + err.Error())
	return false
}

// record is what the file says of the password.
type record struct {
	n, r, p    int
	salt, hash []byte
}

func recordOf(kept *pyjson.Object) (record, error) {
	var one record
	for name, into := range map[string]*int{"n": &one.n, "r": &one.r, "p": &one.p} {
		value, is := kept.Get(name).(int64)
		if !is {
			return one, fmt.Errorf("no %q in it", name)
		}
		*into = int(value)
	}
	for name, into := range map[string]*[]byte{"salt": &one.salt, "hash": &one.hash} {
		text, _ := kept.Get(name).(string)
		value, err := hex.DecodeString(text)
		if err != nil || text == "" {
			return one, fmt.Errorf("no %q in it", name)
		}
		*into = value
	}
	return one, nil
}

// SecondFactor says whether a one-time code is asked with the password.
func (c *Credentials) SecondFactor() bool { return c.secret() != "" }

func (c *Credentials) secret() string {
	secret, _ := c.read().Get("totp_secret").(string)
	return secret
}

// EnableSecondFactor turns the second factor on, or gives it another secret, and says it.
func (c *Credentials) EnableSecondFactor() (secret string, err error) {
	record := c.read()
	if record == nil {
		return "", errors.New("Set the admin password before enabling the second factor") //nolint:staticcheck // said as it is
	}
	random := make([]byte, 20)
	_, _ = rand.Read(random)
	secret = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(random)
	record.Set("totp_secret", secret)
	if err := c.write(record); err != nil {
		return "", err
	}
	c.log.Info("Admin second factor enabled")
	return secret, nil
}

// DisableSecondFactor turns it off.
func (c *Credentials) DisableSecondFactor() error {
	record := c.read()
	if !record.Has("totp_secret") {
		return nil
	}
	record.Delete("totp_secret")
	if err := c.write(record); err != nil {
		return err
	}
	c.log.Info("Admin second factor disabled")
	return nil
}

// VerifyCode says whether a one-time code is the operator's now. One that is taken is not taken again.
func (c *Credentials) VerifyCode(code string) bool {
	secret := c.secret()
	if secret == "" {
		return false
	}
	period, err := periodOf(secret, code, time.Now())
	if err != nil {
		c.log.Error("Unable to use the stored second-factor secret: " + err.Error())
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if period <= c.lastCode {
		return false
	}
	c.lastCode = period
	return true
}

// codeOf is the one-time code of a period for a secret, written in base32.
func codeOf(secret string, period int64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimRight(secret, "=")))
	if err != nil {
		return "", err
	}
	made := hmac.New(sha1.New, key)
	_ = binary.Write(made, binary.BigEndian, period)
	sum := made.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%0*d", codeLength, (binary.BigEndian.Uint32(sum[at:])&0x7fffffff)%1_000_000), nil
}

// periodOf is the period a code is of, around a moment; -1 when it is of none.
func periodOf(secret, code string, now time.Time) (int64, error) {
	code = strings.Join(pytext.Fields(code), "")
	if len(code) != codeLength || strings.Trim(code, "0123456789") != "" {
		return -1, nil
	}
	current := now.Unix() / codePeriod
	for period := current - codeWindow; period <= current+codeWindow; period++ {
		right, err := codeOf(secret, period)
		if err != nil {
			return -1, err
		}
		if subtle.ConstantTimeCompare([]byte(right), []byte(code)) == 1 {
			return period, nil
		}
	}
	return -1, nil
}

// CodeAddress is the otpauth:// address an authenticator app reads, as a picture or typed.
func CodeAddress(secret string) string {
	const issuer, account = "WATA%20Admin", "operator"
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=%d&period=%d", issuer, account, secret, issuer, codeLength, codePeriod)
}
