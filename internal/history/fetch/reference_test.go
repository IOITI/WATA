package fetch

import (
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/reference"
)

func TestAnHoursFileIsReadAsPythonReadsIt(t *testing.T) {
	hour := time.Date(2026, 10, 12, 14, 0, 0, 0, time.UTC)
	reference.Each(t, "kept", func(c struct {
		Raw     []byte               `json:"raw"`
		Most    int                  `json:"most"`
		Data    []byte               `json:"data"`
		Used    int                  `json:"used"`
		Kept    int                  `json:"kept"`
		Error   string               `json:"error"`
		Refused string               `json:"refused"`
		Unread  string               `json:"unread"`
		Ticks   [][3]reference.Float `json:"ticks"`
	}) error {
		asked := base64.StdEncoding.EncodeToString(c.Raw) + " at most " + strconv.Itoa(c.Most)
		if len(c.Raw) > 0 {
			data, used, err := ticksBytes(c.Raw, c.Most)
			if said(err) != c.Error {
				return reference.Different(asked, said(err), c.Error)
			}
			if err == nil && (string(data) != string(c.Data) || used != c.Used) {
				return reference.Different(asked, fmt.Sprint(len(data), " bytes of ", used), fmt.Sprint(len(c.Data), " of ", c.Used))
			}
		}
		kept, err := keptBytes(c.Raw, c.Most)
		if said(err) != c.Refused || err == nil && len(kept) != c.Kept {
			return reference.Different(asked, fmt.Sprint(len(kept), " ", said(err)), fmt.Sprint(c.Kept, " ", c.Refused))
		}
		ticks, err := decodeHour(c.Raw, hour, c.Most)
		// Python's unpacking refuses in words of its own what keeping refuses first.
		if (err != nil) != (c.Unread != "") || err != nil && said(err) != c.Unread {
			return reference.Different(asked, said(err), c.Unread)
		}
		ticks = ticks[:min(len(ticks), 40)]
		if len(ticks) != len(c.Ticks) {
			return reference.Different(asked, len(ticks), len(c.Ticks))
		}
		for i, tick := range ticks {
			if !c.Ticks[i][0].Is(tick.At) || !c.Ticks[i][1].Is(tick.Bid) || !c.Ticks[i][2].Is(tick.Ask) {
				return reference.Different(asked, tick, c.Ticks[i])
			}
		}
		return nil
	})
}

func said(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// server answers as the Python test's did.
type server struct {
	served map[string]string

	mu    sync.Mutex
	asked []string
	times map[string]int
	waits []float64
}

func (s *server) fetch(_ context.Context, url string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.TrimPrefix(url, address()+"/")
	s.asked = append(s.asked, key)
	s.times[key]++
	answer, listed := s.served[key]
	if !listed {
		return nil, false, nil
	}
	if refusals, then, is := strings.Cut(strings.TrimPrefix(answer, "!"), ":"); is && answer[0] == '!' {
		count, _ := strconv.Atoi(refusals)
		if s.times[key] <= count {
			return nil, false, errors.New("503")
		}
		answer = then
	}
	if answer == "none" {
		return nil, false, nil
	}
	content, err := base64.StdEncoding.DecodeString(answer)
	return content, true, err
}

func (s *server) sleep(_ context.Context, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waits = append(s.waits, d.Seconds())
}

type run struct {
	Line    []string          `json:"line"`
	Code    int               `json:"code"`
	Out     string            `json:"out"`
	Err     string            `json:"err"`
	Crashed bool              `json:"crashed"`
	Asked   []string          `json:"asked"`
	Waits   []reference.Float `json:"waits"`
	Report  string            `json:"report"`
	Files   map[string]string `json:"files"`
}

// onOneLine is a text as it is, a usage on one line: where it is cut depends on the length of the command's name.
func onOneLine(text string) string {
	if strings.HasPrefix(text, "usage: ") {
		return strings.Join(strings.Fields(text), " ")
	}
	return text
}

func TestTheCommandDoesWhatPythonsDoes(t *testing.T) {
	reference.Each(t, "command", func(c struct {
		Served []map[string]string `json:"served"`
		Runs   []run               `json:"runs"`
		Spoilt string              `json:"spoilt"`
	}) error {
		root := t.TempDir()
		for i, want := range c.Runs {
			if i == 1 && c.Spoilt != "" {
				if err := os.WriteFile(filepath.Join(root, source, filepath.FromSlash(c.Spoilt)), []byte("spoilt"), 0o600); err != nil {
					return err
				}
			}
			s := &server{served: c.Served[i], times: map[string]int{}}
			line := slices.Clone(want.Line)
			for j := range line {
				line[j] = strings.ReplaceAll(line[j], "{root}", root)
			}
			var out, errs strings.Builder
			code := Command(context.Background(), line, &out, &errs, Asking{Fetch: s.fetch, Sleep: s.sleep})
			asked := strings.Join(want.Line, " ")
			slices.Sort(s.asked)
			slices.Sort(s.waits)
			got := strings.ReplaceAll(out.String(), root, "{root}")
			switch {
			case code != want.Code:
				return reference.Different(asked, fmt.Sprint(code, errs.String()), want.Code)
			case onOneLine(got) != onOneLine(want.Out):
				return reference.Different(asked, got, want.Out)
			case !want.Crashed && onOneLine(errs.String()) != onOneLine(want.Err):
				return reference.Different(asked, errs.String(), want.Err)
			case !slices.Equal(s.asked, want.Asked):
				return reference.Different(asked, s.asked, want.Asked)
			case !slices.EqualFunc(s.waits, want.Waits, func(a float64, b reference.Float) bool { return b.Is(a) }):
				return reference.Different(asked, s.waits, want.Waits)
			}
			report, err := os.ReadFile(filepath.Join(root, "out", "report.json"))
			if err == nil {
				if err := os.Remove(filepath.Join(root, "out", "report.json")); err != nil {
					return err
				}
			}
			if string(report) != want.Report {
				return reference.Different(asked, string(report), want.Report)
			}
			left, err := filesUnder(filepath.Join(root, source))
			if err != nil {
				return err
			}
			for name := range want.Files {
				if left[name] != want.Files[name] {
					return reference.Different(asked+": "+name, left[name], want.Files[name])
				}
			}
			if len(left) != len(want.Files) {
				return reference.Different(asked, len(left), len(want.Files))
			}
		}
		return nil
	}, reference.Renamed{Was: "python -m src.price_history.dukascopy", Is: program})
}

// filesUnder says what is left in a folder: each hour's size and each day's rows.
func filesUnder(root string) (map[string]string, error) {
	found := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == root {
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := strconv.Itoa(len(content))
		if strings.HasSuffix(path, ".csv.gz") {
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer func() { _ = file.Close() }()
			packed, err := gzip.NewReader(file)
			if err != nil {
				return err
			}
			rows, err := io.ReadAll(packed)
			if err != nil {
				return err
			}
			text = string(rows)
		}
		found[filepath.ToSlash(name)] = text
		return nil
	})
	return found, err
}
