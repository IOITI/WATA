package indicators

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const picture = "https://luxalgo-production.s3.amazonaws.com/library/a.png"

func TestLuxAlgosPicturesAreKeptFromItsImageHostUnderItsLibraryAlone(t *testing.T) {
	if shownPicture(picture) != picture {
		t.Error("refused", picture)
	}
	for _, address := range []any{
		"http://luxalgo-production.s3.amazonaws.com/library/a.png", "https://evil.example/library/a.png",
		"https://luxalgo-production.s3.amazonaws.com/private/a.png", picture + "?x=1", picture + "#x",
		"https://luxalgo-production.s3.amazonaws.com/library/a.svg", "https://luxalgo-production.s3.amazonaws.com", nil, 3,
	} {
		if got := shownPicture(address); got != nil {
			t.Error("kept", address)
		}
	}
}

// library answers for LuxAlgo: an indicator, and no list of families.
type library struct{ indicator *pyjson.Object }

func (l library) Read(_ context.Context, tool string, _ *pyjson.Object) (any, error) {
	if tool == "library_get_indicator" {
		return l.indicator, nil
	}
	return nil, errors.New("down")
}

func TestAWriteUpTooLongIsCutAndAFamilyUnnamedIsItsKey(t *testing.T) {
	scripts := pine.NewScripts(t.TempDir())
	script, err := scripts.Create(pine.Draft{Name: "Made up", Source: "//@version=6\nindicator(\"x\")\nplot(close)\n"})
	if err != nil {
		t.Fatal(err)
	}
	d := NewDetails(scripts)
	lux := library{pyjson.Obj("family", "smc-ict", "body_markdown", strings.Repeat("é", MaxHow+500))}
	filled, err := d.FromLuxAlgo(t.Context(), lux, script.ID, "long-made-up", "agent:c0ffee", false)
	if err != nil || fmt.Sprint(filled) != "[how family]" {
		t.Fatal(filled, err)
	}
	how, err := d.How(script.ID)
	if err != nil || pytext.Len(how.Text("text")) != MaxHow || !strings.HasSuffix(how.Text("text"), cut) || how.Text("by") != "agent:c0ffee" {
		t.Fatal(err, how)
	}
	found, err := d.Of(script.ID)
	if err != nil || found.Get("family") != "Smc ict" {
		t.Error(found, err)
	}
}

func TestAHistoryGivesTheNewestVersions(t *testing.T) {
	scripts := pine.NewScripts(t.TempDir())
	script, err := scripts.Create(pine.Draft{Name: "Made up", Source: "//@version=6\nindicator(\"x\")\nplot(close)\n"})
	if err != nil {
		t.Fatal(err)
	}
	d := NewDetails(scripts)
	for i := range historyKept + 3 {
		if _, err := d.SaveHow(script.ID, fmt.Sprintf("Version %d", i+1), int64(i), Operator); err != nil {
			t.Fatal(err)
		}
	}
	history, err := d.History(script.ID)
	if err != nil || len(history) != historyKept || history[0].(*pyjson.Object).Text("text") != fmt.Sprintf("Version %d", historyKept+3) {
		t.Error(len(history), err, history[0])
	}
}
