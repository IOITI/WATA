package backtests

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// formerFolders are what the former backtester left at the root of the folder, beside its runs: its measures.
var formerFolders = []string{"_calibration", "_fetch"}

// former are all that it left there, by name.
func (r *Runs) former() (names []string) {
	entries, err := os.ReadDir(r.Folder)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if runID.MatchString(entry.Name()) || slices.Contains(formerFolders, entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names
}

// answer is one of the Pine runner's answers kept, for the runs asked again.
type answer struct {
	path string
	size int64
	used time.Time // when it was written, or read last
}

// answers are all of them. A run that reads one leaves its file as it was, and the disk says when it was read: the days
// that a configuration's nightly run reads again each evening, the oldest written, are not the first to be pruned.
func (r *Runs) answers() (kept []answer) {
	for file := range filesIn(filepath.Join(r.Folder, cacheFolder)) {
		used := file.info.ModTime()
		if read := readAt(file.info); read.After(used) {
			used = read
		}
		kept = append(kept, answer{file.path, file.info.Size(), used})
	}
	return kept
}

func sizeOf(kept []answer) (total int64) {
	for _, one := range kept {
		total += one.size
	}
	return total
}

// removed deletes a file: false when it was gone already.
func removed(path string) (bool, error) {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// PruneAnswers removes the answers used the longest ago until what is kept holds in its limit. It says how many went.
func (r *Runs) PruneAnswers() (gone int, err error) {
	if r.AnswersKept == nil {
		return 0, nil
	}
	kept := r.answers()
	slices.SortFunc(kept, func(a, b answer) int {
		return cmp.Or(a.used.Compare(b.used), cmp.Compare(a.size, b.size), cmp.Compare(a.path, b.path))
	})
	total := sizeOf(kept)
	for _, one := range kept {
		if total <= *r.AnswersKept {
			break
		}
		if _, err := removed(one.path); err != nil {
			return gone, err
		}
		total -= one.size
		gone++
	}
	return gone, nil
}

// ClearAnswers removes every answer kept, but while a run reads them. It says how many went, and their size.
func (r *Runs) ClearAnswers() (gone int, freed int64, err error) {
	if r.UnderWay() > 0 {
		return 0, 0, refuse.NotPossiblef("A backtest is under way: its answers are read as it goes. Empty the cache once it ends")
	}
	for _, one := range r.answers() {
		was, err := removed(one.path)
		if err != nil {
			return gone, freed, err
		}
		if was {
			gone++
			freed += one.size
		}
	}
	return gone, freed, nil
}

// Storage is what the backtests hold on the disk: the runs, the answers kept, and what the former backtester left.
func (r *Runs) Storage() *pyjson.Object {
	runs, kept, former := r.newest(), r.answers(), r.former()
	var ofRuns, ofFormer int64
	for _, run := range runs {
		ofRuns += bytesIn(string(run))
	}
	formerRuns := 0
	for _, name := range former {
		ofFormer += bytesIn(filepath.Join(r.Folder, name))
		if runID.MatchString(name) {
			formerRuns++
		}
	}
	return pyjson.Obj(
		"runs", pyjson.Obj("count", len(runs), "bytes", ofRuns),
		"signal_cache", pyjson.Obj("count", len(kept), "bytes", sizeOf(kept), "limit", pyjson.OrNull(r.AnswersKept)),
		"former", pyjson.Obj("count", formerRuns, "bytes", ofFormer),
	)
}

// DeleteFormer removes what the former backtester left. It says how many runs went.
func (r *Runs) DeleteFormer() (runs int) {
	for _, name := range r.former() {
		_ = os.RemoveAll(filepath.Join(r.Folder, name)) // what cannot go stays, and is counted again the next time
		if runID.MatchString(name) {
			runs++
		}
	}
	return runs
}
