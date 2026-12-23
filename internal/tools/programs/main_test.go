package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const before = `// Package a does something.
package a

import "fmt"

//go:noinline
func said(x int) string { return fmt.Sprint(x) }
`

func TestCommentsAndLayoutChangeNothing(t *testing.T) {
	same := `package a

import "fmt"

/* said says it. */
//go:noinline
func said(x int) string {
	return fmt.Sprint(
		x, // the number
	)
}
`
	if digest("a.go", []byte(before)) != digest("a.go", []byte(same)) {
		t.Error("a comment or a line's end changes the fingerprint")
	}
}

func TestWhatTheCompilerReadsChangesIt(t *testing.T) {
	for name, other := range map[string]string{
		"a name":      "package a\n\nimport \"fmt\"\n\n//go:noinline\nfunc says(x int) string { return fmt.Sprint(x) }\n",
		"a text":      "package a\n\nimport \"fmt \"\n\n//go:noinline\nfunc said(x int) string { return fmt.Sprint(x) }\n",
		"a directive": "package a\n\nimport \"fmt\"\n\nfunc said(x int) string { return fmt.Sprint(x) }\n",
	} {
		if digest("a.go", []byte(before)) == digest("a.go", []byte(other)) {
			t.Errorf("%s changed is not seen", name)
		}
	}
	if digest("a.sql", []byte("SELECT 1 -- one")) == digest("a.sql", []byte("SELECT 1 -- two")) {
		t.Error("a file that is not Go is compared whole")
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// names lists a folder.
func names(t *testing.T, folder string) []string {
	t.Helper()
	found, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, one := range found {
		all = append(all, one.Name())
	}
	return all
}

func TestOnlyWhatABuildMadeIsRemoved(t *testing.T) {
	root := t.TempDir()
	folder, aside := filepath.Join(root, "bin"), filepath.Join(root, "aside")
	write(t, filepath.Join(aside, "wata-new"), "a program")
	write(t, filepath.Join(folder, "wata-gone"), "a program")
	if err := replace(folder, aside); err == nil {
		t.Error("a folder no build made is replaced")
	}
	write(t, filepath.Join(folder, manifestName), `{"programs": {"wata-gone": {}}}`)
	write(t, filepath.Join(folder, "notes.txt"), "mine")
	if err := replace(folder, aside); err == nil {
		t.Error("a folder that holds something else is replaced")
	}
	if left := names(t, folder); len(left) != 3 {
		t.Errorf("a refusal leaves %v", left)
	}
	if err := os.Remove(filepath.Join(folder, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, finderFile), "")
	if err := replace(folder, aside); err != nil {
		t.Fatal(err)
	}
	if now := names(t, folder); !slices.Equal(now, []string{"wata-new"}) {
		t.Errorf("the folder holds %v", now)
	}
	if err := replaceable(filepath.Join(root, "none")); err != nil {
		t.Error(err)
	}
	write(t, filepath.Join(root, "seen", finderFile), "")
	if err := replaceable(filepath.Join(root, "seen")); err != nil {
		t.Error(err)
	}
}

func TestABuildThatFailsLeavesTheOneBeforeAndTheWayToTheNext(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "go.mod", "module example.org/a\n\ngo 1.27\n")
	write(t, "cmd/one/main.go", "package main\n\nfunc main() {}\n")
	if err := build(t.Context(), "bin"); err != nil {
		t.Fatal(err)
	}
	first := names(t, "bin")
	if !slices.Equal(first, []string{manifestName, "one"}) {
		t.Fatalf("built %v", first)
	}
	// go list takes it, the compiler does not.
	write(t, "cmd/two/main.go", "package main\n\nfunc main() { missing() }\n")
	if err := build(t.Context(), "bin"); err == nil {
		t.Fatal("a program that does not compile is built")
	}
	if now := names(t, "bin"); !slices.Equal(now, first) {
		t.Errorf("a failed build leaves %v", now)
	}
	write(t, "cmd/two/main.go", "package main\n\nfunc main() {}\n")
	if err := os.RemoveAll("cmd/one"); err != nil {
		t.Fatal(err)
	}
	if err := build(t.Context(), "bin"); err != nil {
		t.Fatal(err)
	}
	if now := names(t, "bin"); !slices.Equal(now, []string{manifestName, "two"}) {
		t.Errorf("the next build holds %v", now)
	}
	if left := names(t, "."); !slices.Equal(left, []string{"bin", "cmd", "go.mod"}) {
		t.Errorf("left beside: %v", left)
	}
}
