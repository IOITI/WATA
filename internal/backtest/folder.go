package backtest

import (
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// folder is a run's own: what was asked is there when it starts, and what it finds is written beside, each file whole or
// not at all.
type folder string

func (f folder) path(name string) string { return filepath.Join(string(f), name) }

func (f folder) write(name string, content any) error {
	return jsonfile.Write(f.path(name), content, pyjson.Style{Compact: true})
}

// saidEvery is how often a run says where it is.
const saidEvery = time.Second

// progress is where a run is, which it says in progress.json: the admin shows it, and what it held when a run dies says
// where that was.
type progress struct {
	folder folder
	last   time.Time
	said   *pyjson.Object
	// The day of the TA engine the Pine runner is given, its bars, and its memory at most so far.
	engineDay *pyjson.Object
}

// at says how far a phase is, once a second at most.
func (p *progress) at(phase string, done, total int, day pytime.Date) error {
	p.stage(phase, done, total, day)
	if time.Since(p.last) < saidEvery {
		return nil
	}
	return p.write()
}

// now says it at once.
func (p *progress) now(phase string, done, total int) error {
	p.stage(phase, done, total, pytime.Date{})
	return p.write()
}

func (p *progress) stage(phase string, done, total int, day pytime.Date) {
	p.said = pyjson.Obj("phase", phase, "done", done, "total", total, "day", nil)
	if day != (pytime.Date{}) {
		p.said.Set("day", day.String())
	}
}

// running says at once what the runner is about to be given, in case it is the last thing it is.
func (p *progress) running(begins time.Time, bars int, peak *float64) error {
	p.engineDay = pyjson.Obj("engine_day", begins.UTC().Format(pytime.Zulu), "bars", bars, "runner_peak_mb", nil)
	if peak != nil {
		p.engineDay.Set("runner_peak_mb", *peak)
	}
	return p.folder.write(progressFile, p.whole())
}

func (p *progress) write() error {
	p.last = time.Now()
	return p.folder.write(progressFile, p.whole())
}

func (p *progress) whole() *pyjson.Object {
	whole := p.said.Clone()
	for key, value := range p.engineDay.All() {
		whole.Set(key, value)
	}
	return whole
}

const progressFile = "progress.json"
