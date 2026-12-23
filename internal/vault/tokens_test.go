package vault

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheTokenFileOfBeforeIsPythons(t *testing.T) {
	type question struct {
		Key    string `json:"key"`
		Text   string `json:"text"`
		At     int64  `json:"at"`
		Vector string `json:"vector"`
		Want   string `json:"want"`
	}
	reference.Each(t, "fernets", func(c question) error {
		key, err := hex.DecodeString(c.Key)
		if err != nil {
			return err
		}
		vector, err := hex.DecodeString(c.Vector)
		if err != nil {
			return err
		}
		if got, err := sealFernet(key, c.Text, time.Unix(c.At, 0), vector); err != nil || got != c.Want {
			return reference.Different("sealed: "+c.Text, got, c.Want)
		}
		if got, err := openFernet(key, c.Want); err != nil || got != c.Text {
			return reference.Different("opened: "+c.Text, got, c.Text)
		}
		return nil
	})
}

func TestTheWebServersTokensArePythons(t *testing.T) {
	type token struct{ Want, Error string }
	type question struct {
		Read     string              `json:"read"`
		Sources  map[string]Source   `json:"sources"`
		File     *string             `json:"file"`
		Now      time.Time           `json:"now"`
		Accepted map[string][]string `json:"accepted"`
		Internal token               `json:"internal"`
		Webhook  token               `json:"webhook"`
	}
	reference.Each(t, "web_tokens", func(c question) error {
		r, _ := reader(t, "web_server")
		r.Config.Lay("webserver.persistant.token_path", filepath.Join(t.TempDir(), "folder", "token"))
		if c.File != nil {
			if err := r.KeepTokenFile(*c.File); err != nil {
				return err
			}
		}
		held := &Credentials{values: map[string]*pyjson.Object{}, sources: c.Sources}
		for name, value := range parsed(t, c.Read).(*pyjson.Object).All() {
			held.values[name] = value.(*pyjson.Object)
		}
		tokens := r.WebTokens(held)
		file := "no file"
		if c.File != nil {
			file = "a file of " + *c.File
		}
		for name, want := range c.Accepted {
			if got := tokens.Accepted(name, c.Now); !slices.Equal(got, want) {
				return reference.Different(name+" taken, "+c.Read+", "+file, got, want)
			}
		}
		for name, one := range map[string]struct {
			give func() (string, error)
			want token
		}{InternalToken: {tokens.Internal, c.Internal}, WebhookToken: {tokens.Webhook, c.Webhook}} {
			got, err := one.give()
			said := ""
			if err != nil {
				said = "NoWebServerToken: " + err.Error()
			}
			if got != one.want.Want || said != one.want.Error {
				return reference.Different(name+" given, "+c.Read+", "+file, []string{got, said}, one.want)
			}
		}
		return nil
	})
}

func TestARotationKeepsTheTokenBefore(t *testing.T) {
	at := time.Date(2026, 12, 23, 9, 30, 0, 123456000, time.FixedZone("", 3600))
	first := Rotated(nil, at)
	if got, want := said(t, first.Clone().Set("token", "one"), pyjson.Style{}), `{"token": "one", "previous": null, "rotated_at": "2026-12-23T08:30:00.123456+00:00"}`; got != want {
		t.Errorf("the first: %s", got)
	}
	second := Rotated(first, at)
	before, now := first.Get("token").(string), second.Get("token").(string)
	if second.Get("previous") != before || before == now {
		t.Errorf("the second: %s", said(t, second, pyjson.Style{}))
	}
	for _, token := range []string{before, now} {
		if !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(token) {
			t.Errorf("a token: %s", token)
		}
	}
	for name, grace := range map[string]time.Duration{WebhookToken: time.Hour, InternalToken: 15 * time.Minute} {
		if Grace(name) != grace {
			t.Errorf("%s: the one before is taken for %v", name, Grace(name))
		}
		if got := Accepted(name, second, at.Add(grace-time.Second)); !slices.Equal(got, []string{now, before}) {
			t.Errorf("%s, just before: %v", name, got)
		}
		if got := Accepted(name, second, at.Add(grace)); !slices.Equal(got, []string{now}) {
			t.Errorf("%s, once over: %v", name, got)
		}
	}
	if Grace(TelegramBot) != 0 {
		t.Error("a credential that is no token has a token before")
	}
}

func TestTheTokenFileIsWrittenWithItsSalt(t *testing.T) {
	r, _ := reader(t, "web_server")
	path := filepath.Join(t.TempDir(), "persistent", "token")
	salt := filepath.Join(filepath.Dir(path), ".webserver_key_salt")
	r.Config.Lay("webserver.persistant.token_path", path)
	for _, token := range []string{"first-made-up-token", "second-made-up-token"} {
		before, _ := os.ReadFile(salt)
		if err := r.KeepTokenFile(token); err != nil {
			t.Fatal(err)
		}
		if after := content(t, salt); len(after) != 16 || before != nil && string(before) != after {
			t.Errorf("%s: the salt was %x, and is %x", token, before, after)
		}
		if got := r.tokenFile(); got != token {
			t.Errorf("read again: %q", got)
		}
		for _, one := range []string{path, salt} {
			if got := mode(t, one); got != 0o600 {
				t.Errorf("%s is %o", one, got)
			}
		}
		if err := os.Chmod(path, 0o644); err != nil { // what a hand may have made of it
			t.Fatal(err)
		}
	}
}
