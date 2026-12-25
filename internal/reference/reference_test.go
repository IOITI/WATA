package reference

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAnswersThatAChangeContradictsAreForgottenOnlyWhenAsked(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join("testdata", "python", "sums.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const answers = `{"a": 1, "sum": 2}` + "\n" + `{"a": 2, "sum": 5}` + "\n" + `{"a": 3, "sum": 6}` + "\n"
	if err := os.WriteFile(path, []byte(answers), 0o600); err != nil {
		t.Fatal(err)
	}
	type sum struct{ A, Sum int }
	twice := func(c sum) error {
		if 2*c.A != c.Sum {
			return errors.New("another sum")
		}
		return nil
	}
	t.Setenv("WATA_FORGET", "1")
	Each(t, "sums", twice)
	const left = `{"a": 1, "sum": 2}` + "\n" + `{"a": 3, "sum": 6}` + "\n"
	if kept, err := os.ReadFile(path); err != nil || string(kept) != left {
		t.Errorf("what is left is %q, %v", kept, err)
	}
	// Read with other words, they are kept with their own.
	var read []int
	Each(t, "sums", func(c sum) error { read = append(read, c.Sum); return twice(sum{c.A, 2 * c.A}) }, Renamed{`"sum": 6`, `"sum": 7`})
	if kept, err := os.ReadFile(path); err != nil || string(kept) != left || !slices.Equal(read, []int{2, 7}) {
		t.Errorf("read as %v, what is left is %q, %v", read, kept, err)
	}
	// What a run made of its own is nobody's to change.
	folder := t.TempDir()
	t.Setenv("WATA_REFERENCE", folder)
	t.Chdir(t.TempDir())
	for name, content := range map[string]string{"go.mod": "module a\n", filepath.Join(folder, "sums.jsonl"): `{"a": 1, "sum": 2}` + "\n"} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	Each(t, "sums", twice)
}
