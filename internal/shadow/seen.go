package shadow

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// The monitor writes each result it judges in a file of its log's folder. The shadow keeps them in the database too, so
// that the report, wherever it is run, knows which quotes the shadow had.

// Results follows those files.
type Results struct {
	folder string
	read   map[string]int64 // how far each file has been read
}

// FollowResults begins at what the files hold now: an earlier run's are kept already.
func FollowResults(folder string) *Results {
	r := &Results{folder, map[string]int64{}}
	for _, path := range r.files() {
		if there, err := os.Stat(path); err == nil {
			r.read[path] = there.Size()
		}
	}
	return r
}

func (r *Results) files() []string {
	found, _ := filepath.Glob(filepath.Join(r.folder, "performance_*.jsonl"))
	return found
}

// New gives the quotes written since the last call, a line still being written left for the next.
func (r *Results) New() ([]postgres.Seen, error) {
	var found []postgres.Seen
	now := time.Now().UTC()
	for _, path := range r.files() {
		file, err := os.Open(path)
		if err != nil {
			return found, err
		}
		content, err := io.ReadAll(io.NewSectionReader(file, r.read[path], 1<<30))
		file.Close()
		if err != nil {
			return found, err
		}
		whole := content[:bytes.LastIndexByte(content, '\n')+1]
		r.read[path] += int64(len(whole))
		for line := range bytes.Lines(whole) {
			value, err := pyjson.Unmarshal(line)
			one, is := value.(*pyjson.Object)
			if err != nil || !is {
				continue
			}
			bid, priced := pyjson.Number(one.Get("bid"))
			if !priced {
				continue
			}
			found = append(found, postgres.Seen{PositionID: pytext.Str(one.Get("position_id")), Bid: bid, At: now})
		}
	}
	return found, nil
}

// resultsEvery is how often the files are read.
const resultsEvery = 200 * time.Millisecond

// KeepSeen keeps the quotes the monitor judged, until ctx ends and once more.
func (b *Beside) KeepSeen(ctx context.Context, r *Results) {
	tick := time.NewTicker(resultsEvery)
	defer tick.Stop()
	for ended := false; !ended; {
		select {
		case <-ctx.Done():
			ended = true
		case <-tick.C:
		}
		quotes, err := r.New()
		if err != nil {
			b.Log.Warn("wata-shadow could not read the results: " + err.Error())
		}
		if len(quotes) == 0 {
			continue
		}
		within, stop := context.WithTimeout(context.WithoutCancel(ctx), noteWithin)
		if err := b.Own.ShadowSaw(within, quotes); err != nil {
			b.Log.Warn("wata-shadow could not keep the quotes it saw: " + b.Log.Secrets.Redact(err.Error()))
		}
		stop()
	}
}
