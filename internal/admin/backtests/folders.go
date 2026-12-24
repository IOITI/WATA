package backtests

import (
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// State is where a run stands, or a measure of the turbos.
type State string

// The states. A run that was interrupted waited, or was made, as the admin stopped.
const (
	Queued      State = "queued"
	Running     State = "running"
	Done        State = "done"
	Failed      State = "failed"
	Cancelled   State = "cancelled"
	Interrupted State = "interrupted"
	idle        State = "idle"
)

// The files of a run's folder.
const (
	requestFile   = "request.json" // written last: a folder without one is no run
	settingsFile  = "settings.json"
	statusFile    = "status.json"
	progressFile  = "progress.json"
	summaryFile   = "summary.json"
	outputFile    = "output.log"
	sourcesFolder = "sources"

	journalFile   = "journal.json"     // the signals WATA received that it replays
	raisedFile    = "ta_signals.json"  // those a rule raised
	positionsFile = "positions.json"   // WATA's real positions of its days, to set it beside
	modelFile     = "turbo_model.json" // the measure its turbos are made up from
	executionFile = "execution.json"   // WATA's own orders that its fills are drawn from

	daysFile           = "days.json"
	signalsFile        = "signals.json"
	tradesFile         = "trades.json"
	sweepFile          = "sweep.json"
	edgeFile           = "edge.json"
	baselineFile       = "baseline.json"
	reconciliationFile = "reconciliation.json"
	remadeFile         = "remade.json" // the run that made it again on newer code
)

// linesShown are how many of the last lines of a program's output are shown.
const linesShown = 40

// runID is how a run is named, 20261019-213045-a1b2c3, and the only shape a folder is ever looked for with.
var runID = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{6}$`)

// folder is a run's, by its path.
type folder string

func (f folder) id() string              { return filepath.Base(string(f)) }
func (f folder) file(name string) string { return filepath.Join(string(f), name) }

// there says whether it holds a run.
func (f folder) there() bool {
	info, err := os.Stat(f.file(requestFile))
	return err == nil && info.Mode().IsRegular()
}

// object is the object of one of its files, nil when there is none that can be read.
func (f folder) object(name string) *pyjson.Object { return object(f.file(name)) }

func (f folder) request() *pyjson.Object { return f.object(requestFile) }

// settings are those it was made with.
func (f folder) settings() *pyjson.Object { return f.object(settingsFile).In("settings") }

// madeWith is what a finished run says it was made with: the digest of its code, and WATA's version.
func (f folder) madeWith() *pyjson.Object { return f.object(summaryFile).In("made_with") }

func (f folder) status() *pyjson.Object {
	if status := f.object(statusFile); status.Len() > 0 {
		return status
	}
	return pyjson.Obj("state", string(Failed), "error", "Its state cannot be read")
}

// state is the one its file says, whatever the line says of it.
func (f folder) state() State { return State(f.status().Text("state")) }

// setStatus changes some of its status: keys and their values in turn.
func (f folder) setStatus(changes ...any) error {
	status := f.status()
	for name, value := range pyjson.Obj(changes...).All() {
		status.Set(name, value)
	}
	return write(f.file(statusFile), status)
}

// folder is the one of a run. An id is matched before it makes a path.
func (r *Runs) folder(id string) (folder, error) {
	run := folder(filepath.Join(r.runsRoot(), id))
	if !runID.MatchString(id) || !run.there() {
		return "", ErrUnknown
	}
	return run, nil
}

// FolderOf is the folder of a run, for what reads its files as they are.
func (r *Runs) FolderOf(id string) (string, error) {
	run, err := r.folder(id)
	return string(run), err
}

// folders are those that a run could be in, whether one is there or not.
func (r *Runs) folders() []folder {
	entries, err := os.ReadDir(r.runsRoot())
	if err != nil {
		return nil
	}
	var found []folder
	for _, entry := range entries {
		if runID.MatchString(entry.Name()) {
			found = append(found, folder(filepath.Join(r.runsRoot(), entry.Name())))
		}
	}
	return found
}

// newest are the runs, the newest first.
func (r *Runs) newest() []folder {
	found := slices.DeleteFunc(r.folders(), func(run folder) bool { return !run.there() })
	slices.Reverse(found) // a folder's names are read in their order
	return found
}

// Exists says whether a run is there.
func (r *Runs) Exists(id string) bool {
	_, err := r.folder(id)
	return err == nil
}

var written = pyjson.Style{Indent: 2}

func write(path string, value any) error { return jsonfile.Write(path, value, written) }

// read is the value of a file of JSON, nil when there is none that can be read.
func read(path string) any {
	value, _ := jsonfile.Read(path)
	return value
}

func object(path string) *pyjson.Object {
	found, _ := read(path).(*pyjson.Object)
	return found
}

// tail are the last lines of a program's output.
func tail(path string, lines int) []string {
	content, err := os.ReadFile(path)
	if err != nil || len(content) == 0 {
		return []string{}
	}
	text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(pytext.Decode(content))
	all := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	return all[max(0, len(all)-lines):]
}

// bytesIn is the size of all the files under a folder.
func bytesIn(path string) (total int64) {
	for file := range filesIn(path) {
		total += file.info.Size()
	}
	return total
}

// found is a file under a folder.
type found struct {
	path string
	info fs.FileInfo
}

// filesIn goes through the files under a folder, those that can be read.
func filesIn(root string) iter.Seq[found] {
	return func(yield func(found) bool) {
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil //nolint:nilerr // what cannot be read is left out
			}
			if info, err := os.Stat(path); err == nil && !info.IsDir() && !yield(found{path, info}) {
				return filepath.SkipAll
			}
			return nil
		})
	}
}
