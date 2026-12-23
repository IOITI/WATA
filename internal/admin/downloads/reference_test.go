package downloads

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// child is a downloader that has ended, or that waits to be asked to stop.
type child struct {
	ended chan struct{}
	code  process.Exit
}

func (c *child) Ended() <-chan struct{} { return c.ended }
func (c *child) Exit() process.Exit     { return c.code }
func (c *child) Terminate() {
	select {
	case <-c.ended:
	default:
		close(c.ended)
	}
}
func (c *child) Kill() { c.Terminate() }

type step struct {
	Op        string            `json:"op"`
	Label     string            `json:"label"`
	From      string            `json:"from"`
	To        string            `json:"to"`
	Want      string            `json:"want"`
	Error     string            `json:"error"`
	Status    int               `json:"status"`
	Enabled   bool              `json:"enabled"`
	Days      int               `json:"days"`
	Retain    *int              `json:"retain"`
	Seconds   reference.Float   `json:"seconds"`
	Code      int               `json:"code"`
	Fails     bool              `json:"fails"`
	Waits     bool              `json:"waits"`
	Automatic bool              `json:"automatic"`
	Report    string            `json:"report"`
	Output    string            `json:"output"`
	State     map[string]string `json:"state"`
	Tree      []string          `json:"tree"`
	Events    string            `json:"events"`
	Launched  string            `json:"launched"`
}

func said(t *testing.T, value any) string {
	text, err := pyjson.Marshal(value, pyjson.Style{})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func put(root string, files map[string]string) error {
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func tree(root string) []string {
	found := []string{}
	_ = filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		name, _ := filepath.Rel(root, path)
		name = filepath.ToSlash(name)
		if err == nil && name != "." && !strings.Contains(name, "/_fetch") && !strings.HasSuffix(name, "instruments.json") {
			found = append(found, name)
		}
		return nil
	})
	slices.Sort(found)
	return found
}

func TestTheDownloadsAreKeptAsPythonKeepsThem(t *testing.T) {
	reference.Each(t, "scenes", func(c struct {
		Config string            `json:"config"`
		Now    reference.Float   `json:"now"`
		Files  map[string]string `json:"files"`
		Legacy map[string]string `json:"legacy"`
		Steps  []step            `json:"steps"`
	}) error {
		folder := t.TempDir()
		root, legacy := filepath.Join(folder, "prices"), filepath.Join(folder, "legacy")
		if err := put(root, c.Files); err != nil {
			return err
		}
		if err := put(legacy, c.Legacy); err != nil {
			return err
		}
		now := float64(c.Now)
		var events []any
		launched := []any{}
		var at step
		d := &Downloads{
			History: providers.NewHistory(root),
			Log:     slog.New(slog.DiscardHandler),
			Now:     func() time.Time { return time.UnixMicro(int64(now*1e6 + 0.5)).UTC() },
			Publish: func(kind string, data *pyjson.Object) {
				event := pyjson.Obj("kind", kind)
				for key, value := range data.All() {
					event.Set(key, value)
				}
				events = append(events, event)
			},
			Config: func() (*pyjson.Object, error) {
				read, err := pyjson.UnmarshalString(c.Config)
				object, _ := read.(*pyjson.Object)
				return object, err
			},
		}
		d.Launch = func(arguments []string, output string) (Running, error) {
			words := []any{}
			for _, word := range arguments {
				words = append(words, strings.Replace(word, root, "ROOT", 1))
			}
			launched = append(launched, words)
			if at.Fails {
				return nil, &fs.PathError{Op: "exec", Path: "downloader", Err: syscall.ENOENT}
			}
			file, err := os.OpenFile(output, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				return nil, err
			}
			defer func() { _ = file.Close() }()
			if _, err := file.WriteString(at.Output); err != nil {
				return nil, err
			}
			if at.Report != "" {
				if err := os.WriteFile(arguments[slices.Index(arguments, "--report")+1], []byte(at.Report), 0o600); err != nil {
					return nil, err
				}
			}
			started := &child{ended: make(chan struct{}), code: process.Exit(at.Code)}
			if !at.Waits {
				close(started.ended)
			}
			return started, nil
		}
		d.Adopt(legacy)
		settle := func() {
			d.mu.Lock()
			task := d.task
			d.mu.Unlock()
			if task != nil {
				<-task
			}
		}
		for i, one := range c.Steps {
			at = one
			first, errFirst := pytime.ParseDate(one.From)
			last, errLast := pytime.ParseDate(one.To)
			if err := errors.Join(errFirst, errLast); err != nil {
				return err
			}
			var got string
			var err error
			object := func(value *pyjson.Object, failed error) {
				if err = failed; err == nil {
					got = said(t, value)
				}
			}
			switch one.Op {
			case "coverage":
				object(d.Coverage(first, last, one.Label))
			case "storage":
				got = said(t, d.Storage())
			case "start":
				if _, err = d.Start(first, last, one.Automatic, one.Label); err == nil {
					settle()
					got = said(t, d.Status())
				}
			case "stop":
				if _, err = d.Start(first, last, one.Automatic, one.Label); err == nil {
					if !one.Fails {
						if _, err = d.Stop(); err != nil {
							break
						}
					}
					settle()
					got = said(t, d.Status())
				}
			case "busy":
				at.Waits, at.Fails = true, false
				from := first.Add(-60)
				if _, err = d.Start(from, from, one.Automatic, ""); err != nil {
					break
				}
				seen := []any{d.Status()}
				keep, failed := d.KeepStatus()
				once, failedOnce := d.KeepOnce()
				removed, failedRetain := d.RetainOnce()
				if err = errors.Join(failed, failedOnce, failedRetain); err != nil {
					break
				}
				seen = append(seen, keep, once, removed)
				if _, again := d.Start(from, from, false, ""); again != nil {
					seen = append(seen, again.Error())
				}
				if _, err = d.Stop(); err != nil {
					break
				}
				settle()
				got = said(t, seen)
			case "orphan":
				if err = os.MkdirAll(d.folder(), 0o700); err == nil {
					err = os.WriteFile(d.file("status.json"), []byte(`{"state": "running", "label": "us100"}`), 0o600)
				}
				got = said(t, d.Status())
			case "status":
				got = said(t, d.Status())
			case "set_keep":
				object(d.SetKeep(one.Enabled, one.Days, one.Retain))
			case "keep_status":
				object(d.KeepStatus())
			case "keep_once":
				got, err = d.KeepOnce()
				settle()
			case "retain":
				var removed int
				removed, err = d.RetainOnce()
				got = fmt.Sprint(removed)
			default:
				now += float64(one.Seconds)
			}
			status, message := 0, ""
			var refused *refuse.Error
			switch {
			case errors.As(err, &refused):
				status, message = map[refuse.Kind]int{refuse.Invalid: 422, refuse.NotPossible: 409}[refused.Kind], refused.Error()
			case err != nil:
				return fmt.Errorf("step %d (%s): %w", i, one.Op, err)
			}
			asked := fmt.Sprintf("step %d (%s %s %s..%s) of config %s now %v legacy %v", i, one.Op, one.Label, one.From, one.To, c.Config, now, c.Legacy)
			if status != one.Status || message != one.Error {
				return reference.Different(asked, fmt.Sprint(status, message), fmt.Sprint(one.Status, one.Error))
			}
			if err == nil && got != one.Want {
				return reference.Different(asked, got, one.Want)
			}
			for name, want := range one.State {
				kept, _ := os.ReadFile(d.file(name))
				if string(kept) != want {
					return reference.Different(asked+" "+name, string(kept), want)
				}
			}
			if found := tree(root); one.Op == "retain" && !slices.Equal(found, one.Tree) {
				return reference.Different(asked+" tree", fmt.Sprint(found), fmt.Sprint(one.Tree))
			}
			if events == nil {
				events = []any{}
			}
			if got := said(t, events); got != one.Events {
				return reference.Different(asked+" events", got, one.Events)
			}
			if got := said(t, launched); got != one.Launched {
				return reference.Different(asked+" launched", got, one.Launched)
			}
			events, launched = nil, []any{}
		}
		return nil
	})
}
