// Package elsewhere has a program of the console's (a backtest, a study, the measure of the turbos) run on the server that
// waits, whose processor nobody trades with. The console that leads starts wata-away in the program's place: it sends the
// files of its work to the other console, brings back what the program writes there as it does, and ends as it ended. Whatever
// goes wrong with the other server, the program is run here, as on a WATA alone.
//
// The other console (Host) starts it on what it has of its own: the same release, its copy of the database and of the files,
// once both hold all that the leader had when this was asked.
package elsewhere

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Programs are those that may run there: each reads, and writes nowhere but in its places.
var Programs = []string{"wata-backtest", "wata-study", "wata-turbo-model"}

// The sockets, in the folder that the console has in common with the agent of its server (internal/cluster/agent).
const (
	Socket     = "agent/ready.sock" // leads to the console of the server that is ready to take over
	HostSocket = "own/works.sock"   // where that one answers
)

// asked is what a program is started with there.
type asked struct {
	Version   string   `json:"version"`
	Program   string   `json:"program"`
	Arguments []string `json:"arguments"` // a place in them is {place:0}
	Places    []string `json:"places"`    // the name of each file or folder
	Database  string   `json:"database"`  // how far the leader's was written
	Files     []string `json:"files"`     // the sets of files that it reads

	Within time.Duration `json:"within,omitempty"` // how long it may wait for the copy to hold that
	Room   int           `json:"room,omitempty"`   // the megabytes of memory that have to be free
}

// told is how it goes there.
type told struct {
	Serial  int    `json:"serial"`
	Ended   bool   `json:"ended"`
	Exit    int    `json:"exit"`
	Refused string `json:"refused,omitempty"` // it was not started and will not be, or what it wrote cannot be given back
}

// Here is the code that wata-away ends with when the program is to run on this server, and whoever started it does that. Doubtful is
// the one of a program that came to an answer which may be the doing of the server it ran on: that of the other server is no answer.
const (
	Here     = 75
	Doubtful = 76
)

const (
	askedEntry  = "asked.json"
	toldEntry   = "told.json"
	outputEntry = "output"
	// mostSent is far more than a run's folder, its sources and its signals take.
	mostSent = 2 << 30
)

func placed(i int) string { return "{place:" + strconv.Itoa(i) + "}" }

// inPlaces is what an argument is on the other side: each place by its number, or a number by its place.
func inPlaces(argument string, places []string, back bool) string {
	order := make([]int, len(places))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return len(places[b]) - len(places[a]) }) // the longest first: one may begin with another
	for _, i := range order {
		from, to := places[i], placed(i)
		if back {
			from, to = to, from
		}
		argument = strings.ReplaceAll(argument, from, to)
	}
	return argument
}

// mark tells a file from what it was.
type mark struct {
	size int64
	at   time.Time
}

// marks are the plain files of a place, by their names in the archive: its number, its name, then what is under it. No link is
// followed.
func marks(places []string) (map[string]mark, error) {
	found := map[string]mark{}
	for i, place := range places {
		top := path.Join(strconv.Itoa(i), filepath.Base(place))
		err := filepath.WalkDir(place, func(at string, one fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // it is not there yet, or no more
			}
			if err != nil || !one.Type().IsRegular() {
				return err
			}
			info, err := one.Info()
			if err != nil {
				return nil //nolint:nilerr // gone meanwhile
			}
			under, err := filepath.Rel(place, at)
			if err != nil {
				return err
			}
			found[path.Join(top, filepath.ToSlash(under))] = mark{info.Size(), info.ModTime()}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

// at is where a file of the archive is, among these places.
func at(places []string, name string) (string, error) {
	number, rest, _ := strings.Cut(name, "/")
	i, err := strconv.Atoi(number)
	if err != nil || i < 0 || i >= len(places) || !filepath.IsLocal(rest) {
		return "", fmt.Errorf("%q is in none of the places.", name)
	}
	base, under, _ := strings.Cut(rest, "/")
	if base != filepath.Base(places[i]) {
		return "", fmt.Errorf("%q is in none of the places.", name)
	}
	return filepath.Join(places[i], filepath.FromSlash(under)), nil
}

func adds(to *tar.Writer, name string, content []byte) error {
	if err := to.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err := to.Write(content)
	return err
}

// addsFile adds a file as it is now, whole: one that is written meanwhile is read once, and is another at the next look. One that
// cannot be read is an fs.PathError.
func addsFile(to *tar.Writer, name, from string) error {
	content, err := os.ReadFile(from) //nolint:gosec // one that the walk found
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return adds(to, name, content)
}

// keeps puts a file in its place whole, under a name of its own first.
func keeps(places []string, name string, from io.Reader) error {
	place, err := at(places, name)
	if err != nil {
		return err
	}
	number, _, _ := strings.Cut(name, "/")
	i, _ := strconv.Atoi(number)
	folder := filepath.Dir(places[i])
	root, err := os.OpenRoot(folder) // nothing is written through a link that leads out of it
	if err != nil {
		return err
	}
	defer root.Close()
	inside, err := filepath.Rel(folder, place)
	if err != nil {
		return err
	}
	if err := root.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
		return err
	}
	part := inside + ".coming"
	file, err := root.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, from)
	if err = errors.Join(err, file.Close()); err != nil {
		return errors.Join(err, root.Remove(part))
	}
	return root.Rename(part, inside)
}
