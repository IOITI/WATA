package architecture

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const objects = "github.com/IOITI/wata/internal/pyjson"

// What pyjson writes, the moments and days that whoever writes them turns into text, and the bars of the Pine runner's messages.
var written = map[string]bool{
	"bool": true, "string": true, "int": true, "int64": true, "float64": true, "*math/big.Int": true, "untyped nil": true,
	"[]any": true, "[]string": true, "[]int": true, "[]int64": true, "[]float64": true, "[]*" + objects + ".Object": true, "*" + objects + ".Object": true,
	objects + ".Raw": true, "github.com/IOITI/wata/internal/pynum.Number": true,
	"time.Time": true, "github.com/IOITI/wata/internal/pytime.Date": true, "[]github.com/IOITI/wata/internal/bars.Candle": true,
}

// A value of a type that no answer can say passes every test which has nothing in its place, and fails the answer on the server, where
// there is something: the status of Claude's endpoint did, on 24 December 2026. So each value put into an object, and what each OrNull
// leads to, is held here to what can be written.
func TestAnswersAreMadeOfWhatCanBeWritten(t *testing.T) {
	list := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Dir,Export,GoFiles,Imports", "./internal/...", "./cmd/...")
	list.Dir, list.Stderr = filepath.Join("..", ".."), os.Stderr
	said, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	type pkg struct {
		ImportPath, Dir, Export string
		GoFiles, Imports        []string
	}
	exported, ours := map[string]string{}, []pkg{}
	for read := json.NewDecoder(strings.NewReader(string(said))); ; {
		var one pkg
		if err := read.Decode(&one); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exported[one.ImportPath] = one.Export
		if strings.HasPrefix(one.ImportPath, "github.com/IOITI/wata/") && strings.Contains(strings.Join(one.Imports, " ")+" ", objects+" ") {
			ours = append(ours, one)
		}
	}
	files := token.NewFileSet()
	imports := importer.ForCompiler(files, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exported[path]) })
	looked := 0
	for _, one := range ours {
		var parsed []*ast.File
		for _, name := range one.GoFiles {
			file, err := parser.ParseFile(files, filepath.Join(one.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			parsed = append(parsed, file)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Instances: map[*ast.Ident]types.Instance{}}
		if _, err := (&types.Config{Importer: imports}).Check(one.ImportPath, files, parsed, info); err != nil {
			t.Fatal(err)
		}
		held := func(at token.Pos, given types.Type) {
			looked++
			given = types.Unalias(types.Default(given))
			if _, unseen := given.Underlying().(*types.Interface); unseen {
				return // what it holds was put there somewhere else
			}
			if name := strings.ReplaceAll(types.TypeString(given, nil), "interface{}", "any"); !written[name] {
				t.Errorf("%s: a %s is put into an answer, which cannot say it", files.Position(at), name)
			}
		}
		for _, file := range parsed {
			ast.Inspect(file, func(node ast.Node) bool {
				call, is := node.(*ast.CallExpr)
				if !is {
					return true
				}
				chosen, is := ast.Unparen(call.Fun).(*ast.SelectorExpr)
				if !is || info.Uses[chosen.Sel] == nil || info.Uses[chosen.Sel].Pkg() == nil || info.Uses[chosen.Sel].Pkg().Path() != objects {
					return true
				}
				switch chosen.Sel.Name {
				case "Obj":
					for i := 1; i < len(call.Args) && !call.Ellipsis.IsValid(); i += 2 {
						held(call.Args[i].Pos(), info.Types[call.Args[i]].Type)
					}
				case "Set":
					held(call.Args[1].Pos(), info.Types[call.Args[1]].Type)
				case "OrNull":
					held(call.Pos(), info.Instances[chosen.Sel].TypeArgs.At(0))
				}
				return true
			})
		}
	}
	if looked < 5_000 {
		t.Errorf("%d values looked at: far fewer than there are", looked)
	}
}
