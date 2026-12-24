package release

import (
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/deploy"
)

// The admin alone runs in both languages: its Go program in front of its Python one.
func TestTheAdminRunsInBothLanguagesAndInPythonAgain(t *testing.T) {
	m := withGo(t, console)
	step := m.step(m.switches(console, deploy.Both))
	if step.Text("state") != string(ready) || step.Text("runtime_before") != deploy.Python || step.Text("runtime_after") != deploy.Both {
		t.Error("it moved so:", step.Text("state"), step.Text("runtime_before"), step.Text("runtime_after"))
	}
	if !slices.Equal(m.remade(), []string{console}) || m.pins().language(console) != deploy.Both || m.containers[console].language != deploy.Both {
		t.Error("made again:", m.remade(), "and pinned to", m.pins().language(console))
	}
	for _, one := range m.readStatus().Objects("containers") {
		if one.Text("container") == console && (one.Text("runtime") != deploy.Both || one.Text("kind") != "unchanged") {
			t.Error("it is said", one.Text("kind"), "in", one.Text("runtime"))
		}
	}
	if len(moved(m.switches(console, deploy.Both))) != 0 {
		t.Error("asked again, it moves something")
	}
	step = m.step(m.switches(console, deploy.Python))
	if step.Text("state") != string(ready) || step.Text("runtime_before") != deploy.Both || m.pins().Has(languageVariable(console)) {
		t.Error("back in Python it is", step.Text("state"), "from", step.Text("runtime_before"))
	}
}

func TestNoOtherContainerRunsInBothLanguages(t *testing.T) {
	m := withGo(t, engine)
	want := "Not a language of WATA's: both (python or go)"
	if said := m.refused("runtime", engine, deploy.Both, "--force"); said != want || len(m.remade()) > 0 {
		t.Error("it says", said)
	}
}
