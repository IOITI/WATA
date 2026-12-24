package release

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheNamesAndTheSizesArePythons(t *testing.T) {
	reference.Each(t, "texts", func(c struct {
		Image, Version, Container, Pin, Language, Printed string
		Reclaimed                                         *int64
	}) error {
		if got := versionOf(c.Image); got != c.Version {
			return reference.Different(c.Image, got, c.Version)
		}
		if got := imageVariable(c.Container); got != c.Pin {
			return reference.Different(c.Container, got, c.Pin)
		}
		if got := languageVariable(c.Container); got != c.Language {
			return reference.Different(c.Container, got, c.Language)
		}
		if got := pyjson.OrNull(reclaimed(c.Printed)); got != pyjson.OrNull(c.Reclaimed) {
			return reference.Different(c.Printed, got, pyjson.OrNull(c.Reclaimed))
		}
		return nil
	})
}

func TestTheFilesAreReadAndWrittenAsPythonDoes(t *testing.T) {
	at := layout{base: t.TempDir()}
	path := filepath.Join(at.base, "images.env")
	reference.Each(t, "files", func(c struct {
		Pins, Written, Env, Project string
		Read                        map[string]string
	}) error {
		for name, text := range map[string]string{path: c.Pins, at.env(): c.Env} {
			if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
				return err
			}
		}
		read, err := readPins(path)
		if err != nil {
			return err
		}
		want := &pyjson.Object{}
		for name, value := range c.Read {
			want.Set(name, value)
		}
		if !pyjson.Equal(read.Object, want) {
			return reference.Different(c.Pins, read.Object, want)
		}
		if err := read.write(path); err != nil {
			return err
		}
		if written, err := os.ReadFile(path); err != nil || string(written) != c.Written {
			return reference.Different(c.Pins, string(written), c.Written)
		}
		if project, err := at.project(); err != nil || project != c.Project {
			return reference.Different(c.Env, project, c.Project)
		}
		return nil
	})
}

// fingerprinted is what a container runs of an image, as Python says it.
type fingerprinted struct {
	Code, Libraries, Platform string
	Files, Distributions      map[string]string
	PlatformSaid              string `json:"platform_said"`
}

func TestWhatAnImageRunsIsReadAsPythonDoes(t *testing.T) {
	reference.Each(t, "fingerprints", func(c struct {
		Manifest, Container string
		Python, Go          *fingerprinted
	}) error {
		manifest, err := pyjson.UnmarshalString(c.Manifest)
		if err != nil {
			return err
		}
		for language, want := range map[string]*fingerprinted{deploy.Python: c.Python, deploy.Go: c.Go} {
			got := fingerprint(manifest.(*pyjson.Object), c.Container, language)
			if got == nil && want == nil {
				continue
			}
			if got == nil || want == nil {
				return reference.Different(language, got, want)
			}
			as := fingerprinted{
				Code: got.Code, Libraries: got.Libraries, Platform: got.Platform, Files: got.Files, Distributions: got.Distributions,
				PlatformSaid: got.PlatformSaid,
			}
			if a, b := pyjson.MustMarshal(plain(as), pyjson.Style{SortKeys: true}), pyjson.MustMarshal(plain(*want), pyjson.Style{SortKeys: true}); string(a) != string(b) {
				return reference.Different(language, string(a), string(b))
			}
		}
		return nil
	})
}

func plain(f fingerprinted) *pyjson.Object {
	object := func(of map[string]string) *pyjson.Object {
		found := &pyjson.Object{}
		for key, value := range of {
			found.Set(key, value)
		}
		return found
	}
	return pyjson.Obj("code", f.Code, "libraries", f.Libraries, "platform", f.Platform, "said", f.PlatformSaid, "files", object(f.Files),
		"distributions", object(f.Distributions))
}
