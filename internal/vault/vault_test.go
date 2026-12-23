package vault

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func parsed(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func said(t *testing.T, value any, style pyjson.Style) string {
	t.Helper()
	text, err := pyjson.Marshal(value, style)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// keysFolder lays keys out as the install does: one service's own, and everyone's public ones.
func keysFolder(t *testing.T, private *ecdh.PrivateKey, public map[string]*ecdh.PublicKey) Keys {
	t.Helper()
	folder := t.TempDir()
	write := func(name, kind string, content []byte, err error) {
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: content}), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if private != nil {
		content, err := x509.MarshalPKCS8PrivateKey(private)
		write("own/private.key", "PRIVATE KEY", content, err)
	}
	for role, key := range public {
		content, err := x509.MarshalPKIXPublicKey(key)
		write("public/"+role+".pub", "PUBLIC KEY", content, err)
	}
	return Keys{Folder: folder}
}

// pythonsKey lays in a folder the private key an answer gives, its file's first and last lines left out there.
func pythonsKey(t *testing.T, folder, body string) Keys {
	t.Helper()
	const kind = "PRIVATE KEY"
	path := filepath.Join(folder, "own", "private.key")
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	content := "-----BEGIN " + kind + "-----\n" + body + "\n-----END " + kind + "-----\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return Keys{Folder: folder}
}

func newKey(t *testing.T) *ecdh.PrivateKey {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestWhatPythonSealedOpens(t *testing.T) {
	type question struct {
		Name     string `json:"name"`
		Role     string `json:"role"`
		Private  string `json:"private"`
		Envelope string `json:"envelope"`
		Value    string `json:"value"`
		Error    string `json:"error"`
	}
	reference.Each(t, "sealed", func(c question) error {
		private, err := pythonsKey(t, t.TempDir(), c.Private).Private()
		if err != nil {
			return err
		}
		value, err := Open(c.Name, parsed(t, c.Envelope).(*pyjson.Object), c.Role, private)
		if c.Error != "" {
			if err == nil || err.Error() != c.Error || !errors.Is(err, ErrUnreadable) && !errors.Is(err, ErrNotAReader) {
				return reference.Different(c.Name+" for the "+c.Role, err, c.Error)
			}
			return nil
		}
		if err != nil {
			return reference.Different(c.Name+" for the "+c.Role, err, c.Value)
		}
		if got := said(t, value, pyjson.Style{SortKeys: true}); got != c.Value {
			return reference.Different(c.Name+" for the "+c.Role, got, c.Value)
		}
		return nil
	})
}

func TestAFieldOfAnEnvelopeIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Text string  `json:"text"`
		Hex  *string `json:"hex"`
	}
	reference.Each(t, "encoded", func(c question) error {
		raw, err := field(pyjson.Obj("key", c.Text), "key")
		if (err == nil) != (c.Hex != nil) || err != nil && err.Error() != "a field of the envelope is not base64" {
			return reference.Different(strconv.Quote(c.Text), err, c.Hex)
		}
		if err == nil && hex.EncodeToString(raw) != *c.Hex {
			return reference.Different(strconv.Quote(c.Text), hex.EncodeToString(raw), *c.Hex)
		}
		return nil
	})
}

func TestWhatGoSealsOnlyItsReadersOpen(t *testing.T) {
	trader, admin, other := newKey(t), newKey(t), newKey(t)
	value := pyjson.Obj("token", "123456:made-up-é", "chat_id", "42")
	envelope, err := Seal(TelegramBot, value, map[string]*ecdh.PublicKey{"trader": trader.PublicKey(), "admin": admin.PublicKey()})
	if err != nil {
		t.Fatal(err)
	}
	if got := ReadersOf(envelope); !slices.Equal(got, []string{"admin", "trader"}) {
		t.Errorf("its readers: %v", got)
	}
	// As it comes back from the database: its text read again.
	envelope = parsed(t, said(t, envelope, pyjson.Style{})).(*pyjson.Object)
	for role, key := range map[string]*ecdh.PrivateKey{"trader": trader, "admin": admin} {
		opened, err := Open(TelegramBot, envelope, role, key)
		if err != nil || said(t, opened, pyjson.Style{}) != `{"chat_id": "42", "token": "123456:made-up-\u00e9"}` {
			t.Errorf("opened by the %s: %v, %v", role, opened, err)
		}
	}
	for name, attempt := range map[string]struct {
		credential, role string
		key              *ecdh.PrivateKey
		kind             error
	}{
		"another key":        {TelegramBot, "trader", other, ErrUnreadable},
		"another name":       {WebhookToken, "trader", trader, ErrUnreadable},
		"another reader":     {TelegramBot, "admin", trader, ErrUnreadable},
		"a service left out": {TelegramBot, "scheduler", other, ErrNotAReader},
	} {
		if _, err := Open(attempt.credential, envelope, attempt.role, attempt.key); !errors.Is(err, attempt.kind) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Seal(TelegramBot, value, nil); err == nil || err.Error() != "telegram.bot would be sealed for no service" {
		t.Errorf("sealed for nobody: %v", err)
	}
}

func TestACredentialIsCheckedInPythonsWords(t *testing.T) {
	type question struct {
		Name        string  `json:"name"`
		Given       string  `json:"given"`
		Error       string  `json:"error"`
		Value       string  `json:"value"`
		Fingerprint *string `json:"fingerprint"`
		Public      string  `json:"public"`
	}
	reference.Each(t, "checked", func(c question) error {
		value, err := Check(c.Name, parsed(t, c.Given))
		asked := c.Name + " given " + c.Given
		if c.Error != "" {
			if err == nil || err.Error() != c.Error {
				return reference.Different(asked, err, c.Error)
			}
			return nil
		}
		if err != nil || said(t, value, pyjson.Style{}) != c.Value {
			return reference.Different(asked, []any{value, err}, c.Value)
		}
		want := ""
		if c.Fingerprint != nil {
			want = *c.Fingerprint
		}
		if got := Fingerprint(c.Name, value); got != want {
			return reference.Different(asked+": its last characters", got, want)
		}
		if got := said(t, PublicOf(c.Name, value), pyjson.Style{}); got != c.Public {
			return reference.Different(asked+": what is shown", got, c.Public)
		}
		return nil
	})
}

func TestTheTokensAcceptedArePythons(t *testing.T) {
	type question struct {
		Name  string    `json:"name"`
		Value string    `json:"value"`
		Now   time.Time `json:"now"`
		Want  []string  `json:"want"`
	}
	reference.Each(t, "accepted", func(c question) error {
		value, _ := parsed(t, c.Value).(*pyjson.Object)
		if got := Accepted(c.Name, value, c.Now); !slices.Equal(got, c.Want) {
			return reference.Different(c.Name+" "+c.Value, got, c.Want)
		}
		return nil
	})
}

func TestTheCatalogueIsPythons(t *testing.T) {
	type entry struct {
		Name, Label string
		Readers     []string
		Overlay     map[string]string
		Fingerprint string
		Generated   bool
		SignedIn    bool   `json:"signed_in"`
		OldPlace    string `json:"old_place"`
		Parts       []struct {
			Key, Label, Expected string
			Secret               bool
			Most                 int
		}
	}
	type question struct {
		Roles       []string
		Grace       map[string]float64
		Credentials []entry
	}
	reference.Each(t, "catalog", func(c question) error {
		if !slices.Equal(Roles, c.Roles) {
			return reference.Different("the services with a key", Roles, c.Roles)
		}
		for name, seconds := range c.Grace {
			if graces[name].Seconds() != seconds {
				return reference.Different("how long the token before is taken, "+name, graces[name], seconds)
			}
		}
		ours := make([]entry, len(Catalog))
		for i, one := range Catalog {
			ours[i] = entry{one.Name, one.Label, one.Readers, one.Overlay, one.Fingerprint, one.Generated, one.SignedIn, one.OldPlace, nil}
			if ours[i].Overlay == nil {
				ours[i].Overlay = map[string]string{}
			}
			for _, p := range one.Parts {
				ours[i].Parts = append(ours[i].Parts, struct {
					Key, Label, Expected string
					Secret               bool
					Most                 int
				}{p.Key, p.Label, p.Expected, p.Secret, p.Most})
			}
		}
		got, err := json.Marshal(ours)
		if err != nil {
			return err
		}
		want, err := json.Marshal(c.Credentials)
		if err != nil {
			return err
		}
		if string(got) != string(want) {
			return reference.Different("the credentials", string(got), string(want))
		}
		return nil
	})
}

func TestTheKeysAreReadOrSaidMissing(t *testing.T) {
	private, admin := newKey(t), newKey(t)
	keys := keysFolder(t, private, map[string]*ecdh.PublicKey{"trader": private.PublicKey(), "admin": admin.PublicKey()})
	if read, err := keys.Private(); err != nil || !read.Equal(private) {
		t.Errorf("its own key: %v", err)
	}
	public, err := keys.Public()
	if err != nil || len(public) != 2 || !public["admin"].Equal(admin.PublicKey()) {
		t.Errorf("everyone's keys: %v, %v", public, err)
	}

	none := Keys{Folder: t.TempDir()}
	if _, err := none.Private(); err == nil || !strings.HasPrefix(err.Error(), "No private key at "+none.Folder+"/own/private.key: the keys are made by") {
		t.Errorf("no key: %v", err)
	}
	if public, err := none.Public(); err != nil || len(public) != 0 {
		t.Errorf("nobody's keys: %v, %v", public, err)
	}
	path := filepath.Join(keys.Folder, "own", "private.key")
	if err := os.WriteFile(path, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := keys.Private(); err == nil || err.Error() != "The private key at "+path+" cannot be read (ValueError)" {
		t.Errorf("a file that is no key: %v", err)
	}
}
