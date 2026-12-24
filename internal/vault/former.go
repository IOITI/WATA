package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// A credential that has no row yet is read where it was before PostgreSQL held it: config.json, the environment, or
// the web server's token file.

// Former gives a credential's value at its place of before; nil when there is none. It is read only while it has no row.
func (r *Reader) Former(name string) *pyjson.Object {
	switch name {
	case TelegramBot:
		token, chat := r.Config.Value("telegram.bot_token"), r.Config.Value("telegram.chat_id")
		if !pyjson.Truthy(token) || chat == nil || chat == "" {
			return nil
		}
		return pyjson.Obj("token", token, "chat_id", pytext.Str(chat))
	case WebhookToken, InternalToken: // which were one until v0.43.0
		if token := r.tokenFile(); token != "" {
			return pyjson.Obj("token", token)
		}
	case CapitalLogin:
		login := &pyjson.Object{}
		for _, part := range [][2]string{
			{"api_key", "CAPITAL_API_KEY"}, {"identifier", "CAPITAL_IDENTIFIER"}, {"password", "CAPITAL_PASSWORD"},
		} {
			value := pytext.Strip(r.environment(part[1]))
			if value == "" {
				return nil
			}
			login.Set(part[0], value)
		}
		return login
	case HeartbeatURL:
		if url := pytext.Strip(r.environment("WATA_HEARTBEAT_URL")); url != "" {
			return pyjson.Obj("url", url)
		}
	case SaxoLiveApp, SaxoSimulationApp:
		// The one app config.json held, that of the environment the services ran in.
		if name != "saxo."+r.Config.Text("saxo_auth.env", "live")+".app" {
			return nil
		}
		app := r.Config.Section("authentication.saxo.app_config_object")
		if key, secret := app.Get("AppKey"), app.Get("AppSecret"); pyjson.Truthy(key) && pyjson.Truthy(secret) {
			return pyjson.Obj("app_key", key, "app_secret", secret)
		}
	}
	return nil
}

func (r *Reader) environment(name string) string {
	if r.Environment == nil {
		return os.Getenv(name)
	}
	return r.Environment(name)
}

// tokenFile gives the token the web server's file of before holds, encrypted with webserver.app_secret and the salt
// beside it; "" when there is none. A token is never made up: a service that finds none refuses, or is refused.
func (r *Reader) tokenFile() string {
	path := r.tokenPath()
	encrypted, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	log := named(r.Log, "src.web_server_token")
	salt, err := os.ReadFile(saltBeside(path))
	if err != nil {
		log.Error("The web server's token file cannot be read without its salt")
		return ""
	}
	key, err := r.tokenKey(salt)
	if err != nil {
		log.Error("The web server's token file cannot be decrypted (" + err.Error() + ")")
		return ""
	}
	text, err := openFernet(key, string(encrypted))
	if err != nil {
		log.Error("The web server's token file cannot be decrypted (" + err.Error() + ")")
		return ""
	}
	token := text
	if value, err := pyjson.UnmarshalString(text); err == nil {
		token, _ = value.(string)
	}
	if token != "" {
		r.Secrets.Register("webserver.token", token)
	}
	return token
}

func (r *Reader) tokenPath() string { return r.Config.Text("webserver.persistant.token_path", "") }

func saltBeside(path string) string { return filepath.Join(filepath.Dir(path), ".webserver_key_salt") }

func (r *Reader) tokenKey(salt []byte) ([]byte, error) {
	return FileKey(r.Config.Text("webserver.app_secret", "DEFAULT_SECRET_CHANGE_ME"), salt)
}

// FileKey is the key a token file of before was encrypted with: a secret of the configuration and the salt kept beside
// the file. The web server's file and Saxo's were made so.
func FileKey(secret string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, secret, salt, 100_000, keyBytes)
}

// SealFile encrypts the content of such a file as Python's cryptography.fernet does.
func SealFile(key []byte, text string) (string, error) {
	vector := make([]byte, aes.BlockSize)
	rand.Read(vector)
	return sealFernet(key, text, time.Now(), vector)
}

// OpenFile reads what SealFile, or the Python, wrote. Its error is InvalidToken, as Python names it.
func OpenFile(key []byte, content []byte) (string, error) { return openFernet(key, string(content)) }

// KeepTokenFile writes a token in the file of before, on a server whose credentials are not in PostgreSQL yet. Its salt is
// made when it has none.
func (r *Reader) KeepTokenFile(token string) error {
	const owner = 0o600
	path := r.tokenPath()
	salt, err := os.ReadFile(saltBeside(path))
	if err != nil {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return err
		}
		salt = make([]byte, 16)
		rand.Read(salt)
		if err := keepFile(saltBeside(path), salt, owner); err != nil {
			return err
		}
	}
	key, err := r.tokenKey(salt)
	if err != nil {
		return err
	}
	encrypted, err := SealFile(key, token)
	if err != nil {
		return err
	}
	return keepFile(path, []byte(encrypted), owner)
}

// keepFile writes a file whole, its mode given to it even when it was there.
func keepFile(path string, content []byte, mode os.FileMode) error {
	if err := os.WriteFile(path, content, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

var errInvalidToken = errors.New("InvalidToken")

// sealFernet seals a text as Python's cryptography.fernet does: a version, a moment, a vector, the text by AES-128-CBC, then
// an HMAC of it all; the first half of the key signs, the second encrypts.
func sealFernet(key []byte, text string, now time.Time, vector []byte) (string, error) {
	block, err := aes.NewCipher(key[16:])
	if err != nil {
		return "", err
	}
	padding := aes.BlockSize - len(text)%aes.BlockSize
	padded := append([]byte(text), bytes.Repeat([]byte{byte(padding)}, padding)...)
	cipher.NewCBCEncrypter(block, vector).CryptBlocks(padded, padded)
	signed := append(binary.BigEndian.AppendUint64([]byte{0x80}, uint64(now.Unix())), slices.Concat(vector, padded)...)
	mac := hmac.New(sha256.New, key[:16])
	mac.Write(signed)
	return base64.URLEncoding.EncodeToString(mac.Sum(signed)), nil
}

// openFernet opens what sealFernet, or the Python, sealed.
func openFernet(key []byte, token string) (string, error) {
	const (
		header = 1 + 8 // the version, the moment
		least  = header + aes.BlockSize + aes.BlockSize + sha256.Size
	)
	raw, err := base64.URLEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil || len(raw) < least || raw[0] != 0x80 || (len(raw)-least)%aes.BlockSize != 0 {
		return "", errInvalidToken
	}
	signed, signature := raw[:len(raw)-sha256.Size], raw[len(raw)-sha256.Size:]
	mac := hmac.New(sha256.New, key[:16])
	mac.Write(signed)
	if !hmac.Equal(mac.Sum(nil), signature) {
		return "", errInvalidToken
	}
	block, err := aes.NewCipher(key[16:])
	if err != nil {
		return "", err
	}
	text := signed[header+aes.BlockSize:]
	cipher.NewCBCDecrypter(block, signed[header:header+aes.BlockSize]).CryptBlocks(text, text)
	padding := int(text[len(text)-1])
	if padding == 0 || padding > aes.BlockSize {
		return "", errInvalidToken
	}
	for _, one := range text[len(text)-padding:] {
		if int(one) != padding {
			return "", errInvalidToken
		}
	}
	return string(text[:len(text)-padding]), nil
}
