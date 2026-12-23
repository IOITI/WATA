// Package runnertest gives a test a Pine runner to speak to: one that plays a part written for it, or the real one, where
// it is built.
package runnertest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// standIn, given to a test's program as its first argument, makes it the runner that another one speaks to.
const standIn = "stand-in"

// Main runs the tests of a package that speaks to a runner: its TestMain, whose program is also the one that plays a part.
func Main(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == standIn {
		// It ends by the system's own exit: os.Exit waits a second first where races are looked for.
		if err := play(os.Args[len(os.Args)-1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			syscall.Exit(70)
		}
		syscall.Exit(0)
	}
	// go test always gives a flag of its own. Without one, this is a runner started with other words than its own: it would run
	// these tests, whose runners would run them again, until the machine has no room for one more process.
	if !slices.ContainsFunc(os.Args[1:], func(word string) bool { return strings.HasPrefix(word, "-test.") }) {
		fmt.Fprintln(os.Stderr, "a test's program runs its tests for go test alone")
		syscall.Exit(70)
	}
	os.Exit(m.Run())
}

// Playing is the command of a runner that plays a part, for each line it is told a list of what it does, and the file where
// the lines are kept.
func Playing(t testing.TB, part string) (command []string, heard string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "part")
	if err := os.WriteFile(path, []byte(part), 0o666); err != nil {
		t.Fatal(err)
	}
	return []string{program(t), standIn, path}, path + ".heard"
}

// Node is a Node that plays the part held in the file it is given as its program, however it is confined.
func Node(t testing.TB) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "node")
	script := fmt.Sprintf("#!/bin/sh\nfor program; do :; done\nexec '%s' %s \"$program\"\n", program(t), standIn)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func program(t testing.TB) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// Real is where Node and the runner are. The test is passed over where the runner is not built, or Node is older than 22,
// the first that confines a program.
func Real(t testing.TB) (node, runner string) {
	t.Helper()
	root, err := os.Getwd()
	for ; err == nil; root = filepath.Dir(root) {
		if _, missing := os.Stat(filepath.Join(root, "go.mod")); missing == nil || root == filepath.Dir(root) {
			break
		}
	}
	runner = filepath.Join(root, "src", "ta_engine", "runner", "runner.mjs")
	if _, err := os.Stat(runner); err != nil {
		t.Skip("the Pine runner is not built here")
	}
	node, err = exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	said, err := exec.CommandContext(t.Context(), node, "--version").Output()
	major, _, _ := strings.Cut(strings.TrimPrefix(string(said), "v"), ".")
	if number, wrong := strconv.Atoi(major); err != nil || wrong != nil || number < 22 {
		t.Skipf("Node is %s", said)
	}
	return node, runner
}
