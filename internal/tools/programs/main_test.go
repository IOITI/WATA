package main

import (
	"os"
	"path/filepath"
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

func TestOnlyWhatABuildMadeIsRemoved(t *testing.T) {
	folder := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("wata-gone", "a program")
	if err := empty(folder); err == nil {
		t.Error("a folder no build made is emptied")
	}
	write(manifestName, `{"programs": {"wata-gone": {}}}`)
	write("notes.txt", "mine")
	if err := empty(folder); err == nil {
		t.Error("a folder that holds something else is emptied")
	}
	if err := os.Remove(filepath.Join(folder, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	if err := empty(folder); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(folder); len(left) != 0 {
		t.Errorf("%v is left", left)
	}
	if err := empty(filepath.Join(folder, "new")); err != nil {
		t.Error(err)
	}
}
