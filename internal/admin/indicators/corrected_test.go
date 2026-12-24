package indicators

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/rulechecks"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/web"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func TestALibraryIsNotTestedAsARule(t *testing.T) {
	scripts := pine.NewScripts(t.TempDir())
	library, err := scripts.Create(pine.Draft{Name: "Tools", Source: "//@version=6\nlibrary(\"Tools\")\nexport one() => 1\n"})
	if err != nil {
		t.Fatal(err)
	}
	pages := &Pages{Shelf: Shelf{Scripts: scripts}, Checks: &rulechecks.Checks{}}
	_, err = pages.testAsRule(httptest.NewRequest("POST", "/", nil), &askedAsRule{byVersion: byVersion{ID: library.ID, Number: 1}})
	if err == nil || !strings.Contains(err.Error(), "A library is tested through the scripts that import it") {
		t.Error(err)
	}
}

func TestAScriptIsDownloadedWhateverItsNameIsWrittenIn(t *testing.T) {
	scripts := pine.NewScripts(t.TempDir())
	pages := &Pages{Shelf: Shelf{Scripts: scripts}}
	for name, want := range map[string]string{
		"Kernel été":  "attachment; filename=\"Kernel-\xe9t\xe9.pine\"", // as Python writes it, in Latin-1
		"Тренд (new)": "attachment; filename=\"ID.pine\"; filename*=UTF-8''%D0%A2%D1%80%D0%B5%D0%BD%D0%B4--new.pine",
	} {
		script, err := scripts.Create(pine.Draft{Name: name, Source: "//@version=6\nindicator(\"One\")\nplot(close)\n"})
		if err != nil {
			t.Fatal(err)
		}
		given, err := pages.download(nil, &byID{ID: script.ID})
		if err != nil {
			t.Error(name, err)
			continue
		}
		if got := given.(*web.Content).Headers["Content-Disposition"]; got != strings.ReplaceAll(want, "ID", script.ID) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
