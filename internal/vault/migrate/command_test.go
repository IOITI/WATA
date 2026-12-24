package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/vault"
)

func TestKeysAreMadeOnceAndNoneReplaced(t *testing.T) {
	root := t.TempDir()
	ask := func(arguments ...string) (int, string, string) {
		var out, wrong bytes.Buffer
		code := Command(t.Context(), arguments, &out, &wrong)
		return code, out.String(), wrong.String()
	}
	code, out, _ := ask("keygen", "--root", root)
	if code != 0 || !strings.HasPrefix(out, "Keys made for: "+strings.Join(vault.Roles, ", ")+"\n") {
		t.Fatalf("%d %q", code, out)
	}
	private := filepath.Join(root, vault.Roles[0], "private.pem")
	before, _ := os.ReadFile(private)
	code, out, _ = ask("--root="+root, "keygen")
	if code != 0 || !strings.HasPrefix(out, "Every service has its key already (10).\nKeep a copy of "+root+":") {
		t.Errorf("%d %q", code, out)
	}
	if after, _ := os.ReadFile(private); !bytes.Equal(before, after) {
		t.Error("a key was replaced")
	}
	for _, wrongly := range [][]string{nil, {"other"}, {"keygen", "--what"}} {
		if code, out, wrong := ask(wrongly...); code != 2 || out != "" || !strings.HasPrefix(wrong, "usage: python -m src.vault ") {
			t.Errorf("%v: %d %q %q", wrongly, code, out, wrong)
		}
	}
}

func TestTheEnvFileIsReadAndNothingOfItRun(t *testing.T) {
	got := envLines("# a comment\n\nexport A = 'one two' \nB=\"x\"y\nC=\"\nno equals\nD=$(run)\nA2==\n export  E=''\r\nF='a\"")
	want := map[string]string{"A": "one two", "B": "\"x\"y", "C": "\"", "D": "$(run)", "A2": "=", "E": "", "F": "'a\""}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s is %q, not %q", name, got[name], value)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%v", got)
	}
}

func TestWhatThePurgeAsksForBeforeItClearsAnything(t *testing.T) {
	got := needed("simulation", over(nil))
	want := []string{vault.TelegramBot, vault.WebhookToken, vault.InternalToken, "saxo.simulation.app"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}
