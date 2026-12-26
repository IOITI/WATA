// Package shipped is what an image of WATA holds, said from inside it: container by container, for a deploy to compare two
// releases on (watactl manifest), and whether the release would run on the server that is to have it (watactl check-image).
package shipped

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Service is one of WATA's, and what it runs of an image.
type Service struct {
	Container, Role string
	// Children are the programs that it starts itself: a change of one is a change of the service.
	Children []string
	// Reads are the folders that it or one of its children reads there, built by package.sh of admin_ui.
	Reads []string
}

// What package.sh builds beside the programs, in the image where the programs look for it.
const (
	pages   = "src/admin/static"
	runner  = "src/ta_engine/runner"
	checker = "src/ta_engine/checker"
)

// Services are those of the compose file, in the order that a deploy looks at them.
var Services = []Service{
	{Container: "web_server1", Role: "web_server"},
	{Container: "telegram1", Role: "telegram"},
	{Container: "scheduler1", Role: "scheduler"},
	{Container: "trader1", Role: "trader"},
	{Container: "position_monitor1", Role: "position_monitor"},
	{Container: "watchlist_manager1", Role: "watchlist_manager"},
	{
		Container: "admin1", Role: "admin", Reads: []string{pages, runner, checker},
		Children: []string{"wata-away", "wata-backtest", "wata-dukascopy", "wata-study", "wata-turbo-model"},
	},
	{Container: "service_control1", Role: "service_control"},
	{Container: "price_recorder1", Role: "price_recorder"},
	{Container: "capital_feed1", Role: "capital_feed"},
	{Container: "ta_engine1", Role: "ta_engine", Reads: []string{runner}},
}

// Program is the one that a service runs, as the compose file names it: /app/bin/wata-web-server.
func (s *Service) Program() string { return "wata-" + strings.ReplaceAll(s.Role, "_", "-") }

// built is what the build wrote beside the programs (bin/manifest.json, internal/tools/programs).
type built struct {
	Go        string             `json:"go"`
	Programs  map[string]program `json:"programs"`
	Files     map[string]string  `json:"files"` // each one's digest
	Backtests string             `json:"backtests"`
}

// program is what one is made of: files of WATA, and the version of each library.
type program struct {
	Files   []string          `json:"files"`
	Modules map[string]string `json:"modules"`
}

func builtIn(root string) (*built, error) {
	content, err := os.ReadFile(filepath.Join(root, "bin", "manifest.json"))
	if err != nil {
		return nil, err
	}
	found := &built{}
	return found, json.Unmarshal(content, found)
}

// Manifest is what each service runs of the release in a folder: its files and libraries, and what is under them all. A
// service whose program is not there has nothing.
//
// Its form is the one that the releases before 1.2.0 read too, whose image held each service in Python beside: going back to
// one of them, its watadeploy has the Go's part of what it finds running.
func Manifest(ctx context.Context, root string) (*pyjson.Object, error) {
	made, err := builtIn(root)
	if err != nil {
		return nil, err
	}
	version, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return nil, err
	}
	files, containers := &pyjson.Object{}, &pyjson.Object{}
	for _, s := range Services {
		entry := pyjson.Obj("role", s.Role)
		containers.Set(s.Container, entry)
		if _, there := made.Programs[s.Program()]; !there {
			continue
		}
		runs, libraries := map[string]string{}, map[string]string{}
		for _, name := range append([]string{s.Program()}, s.Children...) {
			for _, path := range made.Programs[name].Files {
				runs[path] = made.Files[path]
			}
			maps.Copy(libraries, made.Programs[name].Modules)
		}
		for _, folder := range s.Reads {
			if err := digests(root, folder, runs); err != nil {
				return nil, err
			}
		}
		for path, digest := range runs {
			files.Set(path, digest)
		}
		entry.Set("go", pyjson.Obj(
			"files", slices.Sorted(maps.Keys(runs)), "code", ofAll(runs, "="),
			"distributions", objectOf(libraries), "libraries", ofAll(libraries, "=="),
		))
	}
	return pyjson.Obj(
		"manifest", 1, "version", pytext.Strip(string(version)), "platform", platform(ctx, made.Go), "files", files, "containers", containers,
	), nil
}

// digests adds the digest of each file of a folder of the image.
func digests(root, folder string, into map[string]string) error {
	return filepath.WalkDir(filepath.Join(root, filepath.FromSlash(folder)), func(at string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			return err
		}
		name, err := filepath.Rel(root, at)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(at)
		into[filepath.ToSlash(name)] = Digest(content)
		return err
	})
}

// ofAll is the digest of names and their values, whatever order they come in.
func ofAll(values map[string]string, between string) string {
	var parts [][]byte
	for _, name := range slices.Sorted(maps.Keys(values)) {
		parts = append(parts, []byte(name+between+values[name]))
	}
	return Digest(parts...)
}

func objectOf(values map[string]string) *pyjson.Object {
	found := &pyjson.Object{}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		found.Set(name, values[name])
	}
	return found
}

// Digest is a fingerprint, of parts that are told apart.
func Digest(parts ...[]byte) string {
	hashed := sha256.New()
	for _, part := range parts {
		hashed.Write(part)
		hashed.Write([]byte{0})
	}
	return hex.EncodeToString(hashed.Sum(nil))[:16]
}

// platform is what every service has under it: the Go it was built with, Node, and the system's packages.
func platform(ctx context.Context, golang string) *pyjson.Object {
	var system any
	if packages := said(ctx, "dpkg-query", "-W", "-f", `${Package}=${Version}\n`); packages != "" {
		lines := strings.Split(packages, "\n")
		slices.Sort(lines)
		system = Digest([]byte(strings.Join(lines, "\n")))
	}
	found := pyjson.Obj("go", golang, "node", pyjson.TextOrNull(said(ctx, "node", "--version")), "system", system)
	return found.Set("go_digest", Digest(pyjson.MustMarshal(found, pyjson.Style{SortKeys: true})))
}

// said is what a program of the image prints, "" when it is not there or fails.
func said(ctx context.Context, name string, arguments ...string) string {
	within, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	printed, err := exec.CommandContext(within, name, arguments...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(printed))
}
