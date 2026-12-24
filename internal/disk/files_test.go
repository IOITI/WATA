package disk

import (
	"os"
	"path/filepath"
	"testing"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): a sample cut in the middle of a letter, or spoiled
// by the disk, stopped the page of the disk whole.
func TestASampleThatIsNotUTF8CostsNoOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), SamplesFile)
	good := func(at string) string { return `{"at": "` + at + `", "filesystems": []}` + "\n" }
	text := good("2026-12-01T10:00:00+00:00") + "{\"at\": \"2026-12-01T11:00:00+00:00\", \"why\": \"\xff\xfe\"}\n\xc3\n" + good("2026-12-01T12:00:00+00:00") + "{\"at\": \"2026-12-01T13:00:00+00:00\", \"why\": \"\xc3"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	kept := ReadSamples(path)
	if len(kept) < 2 || kept[0].At.Hour() != 10 || kept[len(kept)-1].At.Hour() != 12 {
		t.Errorf("%d samples are read", len(kept))
	}
	if ReadLatest(path) != nil {
		t.Error("the newest is read of several")
	}
}
