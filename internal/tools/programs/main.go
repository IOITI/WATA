// Command programs builds WATA's Go programs (cmd/) for the server, and writes beside them what each is made of:
//
//	go run ./internal/tools/programs -o bin      (./go_build.sh, which package.sh and CI run)
//
// bin/manifest.json is what a deploy compares two releases on (internal/release/shipped): a container that runs a Go
// program is recreated when a file of that program changed, comments and layout left out, or a library's version, and
// not when another program's did.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

// The server: Debian on x86-64, any processor of it, no C library called.
var target = []string{"GOOS=linux", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0"}

const manifestName = "manifest.json"

// What macOS leaves in a folder that was looked at: nobody's.
const finderFile = ".DS_Store"

// manifest says what the programs are made of.
type manifest struct {
	Go       string             `json:"go"`
	Programs map[string]program `json:"programs"`
	Files    map[string]string  `json:"files"`
	// What a backtest is known to be made with (backtests.go).
	Backtests string `json:"backtests"`
}

// program is one of them: the files of WATA it is made of, and the version of each library.
type program struct {
	Files   []string          `json:"files"`
	Modules map[string]string `json:"modules"`
}

// listed is a package as go list gives it.
type listed struct {
	ImportPath string
	Name       string
	Dir        string
	Standard   bool
	Module     *struct {
		Path    string
		Version string
		Main    bool
		Dir     string
	}
	GoFiles    []string
	EmbedFiles []string
	Deps       []string
}

func main() {
	folder := flag.String("o", "bin", "the folder the programs are put in, in the place of an earlier build's")
	backtests := flag.Bool("backtests", false, "build nothing, and say what a backtest is made with")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	do := func() error { return build(ctx, *folder) }
	if *backtests {
		do = func() error { return sayBacktests(ctx) }
	}
	if err := do(); err != nil {
		fmt.Fprintln(os.Stderr, "programs:", err)
		os.Exit(1)
	}
}

// sayBacktests gives the fingerprint alone, for a console whose programs are built otherwise (admin_ui/dev/console.py).
func sayBacktests(ctx context.Context) error {
	packages, err := list(ctx)
	if err != nil {
		return err
	}
	made, err := describe(packages)
	fmt.Println(made.Backtests)
	return err
}

func build(ctx context.Context, folder string) error {
	packages, err := list(ctx)
	if err != nil {
		return err
	}
	made, err := describe(packages)
	if err != nil {
		return err
	}
	if len(made.Programs) == 0 {
		return errors.New("cmd/ holds no program")
	}
	if err := replaceable(folder); err != nil {
		return err
	}
	// Built aside, then put in place whole: one that fails leaves the folder as it was, for the next.
	aside, err := os.MkdirTemp(filepath.Dir(filepath.Clean(folder)), ".bin-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(aside)
	if err := compile(ctx, made, aside); err != nil {
		return err
	}
	return replace(folder, aside)
}

// compile builds the programs into a folder, and writes the manifest beside them.
func compile(ctx context.Context, made manifest, folder string) error {
	// The same code gives the same bytes wherever it is built: no path, no time, no commit of this machine.
	command := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", folder+string(filepath.Separator), "./cmd/...")
	command.Env = append(os.Environ(), target...)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("go build: %w", err)
	}
	content, err := json.MarshalIndent(made, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(folder, manifestName), append(content, '\n'), 0o644); err != nil {
		return err
	}
	for _, name := range sortedKeys(made.Programs) {
		built, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			return err
		}
		fmt.Printf("%s: %d files, %d libraries, %.1f MB, sha256 %x\n", name, len(made.Programs[name].Files), len(made.Programs[name].Modules),
			float64(len(built))/1e6, sha256.Sum256(built))
	}
	fmt.Println("backtests: made with", made.Backtests)
	return nil
}

// replaceable refuses a folder that holds what no build made, whatever was meant by it: its content is about to go.
func replaceable(folder string) error {
	found, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	found = slices.DeleteFunc(found, func(one fs.DirEntry) bool { return one.Name() == finderFile })
	if len(found) == 0 {
		return nil
	}
	var before manifest
	if content, err := os.ReadFile(filepath.Join(folder, manifestName)); err != nil || json.Unmarshal(content, &before) != nil {
		return fmt.Errorf("%s holds something and no %s of an earlier build: nothing is removed from it", folder, manifestName)
	}
	for _, one := range found {
		if _, made := before.Programs[one.Name()]; !made && one.Name() != manifestName {
			return fmt.Errorf("%s holds %s, which no build made: nothing is removed from it", folder, one.Name())
		}
	}
	return nil
}

// replace puts what was built aside in the folder's place: a program gone since the build before must not ship.
func replace(folder, aside string) error {
	if err := replaceable(folder); err != nil {
		return err
	}
	if err := os.Chmod(aside, 0o755); err != nil {
		return err
	}
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	return os.Rename(aside, folder)
}

// list asks go list for the programs and every package they are made of, as built for the server.
func list(ctx context.Context) (map[string]listed, error) {
	command := exec.CommandContext(ctx, "go", "list", "-deps", "-json=ImportPath,Name,Dir,Standard,Module,GoFiles,EmbedFiles,Deps", "./cmd/...")
	command.Env = append(os.Environ(), target...)
	command.Stderr = os.Stderr
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	found := map[string]listed{}
	for decoder := json.NewDecoder(bytes.NewReader(output)); ; {
		var one listed
		if err := decoder.Decode(&one); errors.Is(err, io.EOF) {
			return found, nil
		} else if err != nil {
			return nil, err
		}
		found[one.ImportPath] = one
	}
}

func describe(packages map[string]listed) (manifest, error) {
	made := manifest{Go: runtime.Version(), Programs: map[string]program{}, Files: map[string]string{}}
	for _, path := range sortedKeys(packages) {
		main := packages[path]
		if main.Name != "main" || main.Module == nil || !main.Module.Main {
			continue
		}
		one := program{Modules: map[string]string{}}
		for _, needed := range append([]string{path}, main.Deps...) {
			part, known := packages[needed]
			switch {
			case !known || part.Standard || part.Module == nil: // Go's own, said by its version
			case !part.Module.Main:
				one.Modules[part.Module.Path] = part.Module.Version
			default:
				for _, name := range slices.Concat(part.GoFiles, part.EmbedFiles) {
					file, err := filepath.Rel(part.Module.Dir, filepath.Join(part.Dir, name))
					if err != nil {
						return made, err
					}
					file = filepath.ToSlash(file)
					if made.Files[file] == "" {
						content, err := os.ReadFile(filepath.Join(part.Dir, name))
						if err != nil {
							return made, err
						}
						made.Files[file] = digest(name, content)
					}
					one.Files = append(one.Files, file)
				}
			}
		}
		slices.Sort(one.Files)
		made.Programs[filepath.Base(path)] = one
	}
	runner, err := runnerDigest(runnerFile)
	made.Backtests = backtestsMadeWith(made.Files, runner)
	return made, err
}

// digest is a file's fingerprint: of what the compiler reads of a Go file (its comments and its layout left out, its
// //go: directives kept), of the bytes of any other.
func digest(name string, content []byte) string {
	hashed := sha256.New()
	if !strings.HasSuffix(name, ".go") {
		hashed.Write(content)
		return hex.EncodeToString(hashed.Sum(nil))[:16]
	}
	var words scanner.Scanner
	files := token.NewFileSet()
	words.Init(files.AddFile(name, files.Base(), len(content)), content, nil, scanner.ScanComments)
	// A line's end, or a comma before one, that a closing bracket follows: there in one layout and not in another.
	var separator string
	for {
		_, kind, text := words.Scan()
		if kind == token.COMMENT && !strings.HasPrefix(text, "//go:") {
			continue
		}
		if kind != token.RPAREN && kind != token.RBRACE && kind != token.RBRACK {
			hashed.Write([]byte(separator))
		}
		separator = ""
		switch kind {
		case token.EOF:
			return hex.EncodeToString(hashed.Sum(nil))[:16]
		case token.SEMICOLON:
			separator = ";\x00"
		case token.COMMA:
			separator = ",\x00"
		default:
			fmt.Fprintf(hashed, "%d %s\x00", kind, text)
		}
	}
}

func sortedKeys[V any](of map[string]V) []string {
	keys := make([]string, 0, len(of))
	for key := range of {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
