package editor

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/catalog"
)

func TestWhatThePageMayChangeIsWhatTheEditorTakes(t *testing.T) {
	aRule := regexp.MustCompile(`\[[^\]]*\]`)
	under := func(path string, starts []string) bool {
		return slices.ContainsFunc(starts, func(start string) bool { return path == start || strings.HasPrefix(path, start+".") })
	}
	for _, param := range catalog.Params() {
		path, taken := aRule.ReplaceAllString(param.Path, ""), false
		switch {
		case under(path, protected):
			taken = param.Access == catalog.Server
		case under(path, editable):
			taken = param.Access == catalog.Editable || param.Access == catalog.Unused
		default:
			taken = param.Access != catalog.Editable
		}
		if !taken {
			t.Errorf("%s is said to be %s", param.Path, param.Access)
		}
		if slices.Contains(secretPaths, param.Path) && (param.Kind != "secret" || param.Access != catalog.Credential && param.Access != catalog.Server) {
			t.Errorf("%s is a secret, said to be %s, %s", param.Path, param.Kind, param.Access)
		}
	}
}

// An audit entry goes to Telegram, which refuses what is too long: it names a few of the keys changed, each in short.
func TestAnAuditEntryNamesTheKeysInShort(t *testing.T) {
	saved := &Saved{Changes: []catalog.Change{{Path: strings.Repeat("é", longest)}, {Path: strings.Repeat("k", longest+1)}}}
	if said, want := saved.Said(), "Changed "+strings.Repeat("é", longest)+", "+strings.Repeat("k", longest-1)+"…"; !strings.HasPrefix(said, want) {
		t.Errorf("%s, and not %s", said, want)
	}
	for range mostNamed {
		saved.Changes = append(saved.Changes, catalog.Change{Path: "another"})
	}
	if said := saved.Said(); strings.Count(said, "another") != mostNamed-2 || !strings.Contains(said, "2 more") {
		t.Error(said)
	}
}
