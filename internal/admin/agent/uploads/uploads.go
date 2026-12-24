// Package uploads keeps the files the operator attaches to a conversation with the AI agent from their computer: a
// screenshot, a PDF, a CSV, a Pine script. A file is staged when it is chosen, an hour at most, until the request that
// sends it; it is then kept with its conversation (the store's attachments) and sent to the Claude API with each of its
// requests.
//
// What a file is comes from its first bytes (an image, a PDF) or from its name and its text (UTF-8, no NUL byte). A text
// is cleaned of the shapes of secrets before it is kept, as a log line is; an image or a PDF cannot be, and goes as it
// is. Ids are made here and matched against their pattern before any path is built: a file's own name is only ever said.
package uploads

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// What a file may be.
const (
	Image = "image"
	PDF   = "pdf"
	Text  = "text"
)

// The limits.
const (
	// Largest is the most any file may weigh; an image as the Claude API takes one, a PDF of a few dozen pages.
	Largest  = 5 * 1024 * 1024
	textMost = 200 * 1024 // a text of about 50,000 tokens
	// StagedSeconds is how long a file chosen is staged, and MaxStaged how many wait at most.
	StagedSeconds = 3600
	MaxStaged     = 10
	maxName       = 120
	mask          = "***"
)

var (
	suffixes = []string{".csv", ".tsv", ".pine", ".txt", ".json", ".md"}
	fileID   = regexp.MustCompile(`^f[0-9a-f]{10}\n?$`)
	control  = regexp.MustCompile(`[\x00-\x1f\x7f]`)
)

// ErrUnknown is what an error wraps when no such file is staged: never staged, removed, sent already, or kept past its
// hour. Such an error is also a refusal of the kind refuse.NotFound.
var ErrUnknown = errors.New("no such file")

func unknown(id string) error {
	return &refuse.Error{Kind: refuse.NotFound, Said: "No file " + pytext.Repr(id), Cause: ErrUnknown}
}

// SaidName is a file's name as it is said: its last part, without control characters, cut short.
func SaidName(name string) string {
	name = strings.ReplaceAll(control.ReplaceAllString(name, ""), "\\", "/")
	name = pytext.Strip(name[strings.LastIndexByte(name, '/')+1:])
	if pytext.Len(name) > maxName {
		dot := strings.LastIndexByte(name, '.')
		if dot >= 0 && pytext.Len(name[dot+1:]) <= 8 {
			suffix := name[dot+1:]
			name = pytext.Head(name[:dot], maxName-pytext.Len(suffix)-2) + "…." + suffix
		} else {
			name = pytext.Head(name, maxName-1) + "…"
		}
	}
	if name == "" {
		return "file"
	}
	return name
}

// Checked is a file as it is kept.
type Checked struct {
	Kind, MediaType string
	Data            []byte // a text cleaned
	Masked          int    // how many values looking like secrets were masked
}

// Check says what a file is, or refuses it with why (refuse.Invalid). redact cleans a text of secrets.
func Check(name string, data []byte, redact func(string) string) (Checked, error) {
	if len(data) == 0 {
		return Checked{}, refuse.Invalidf("This file is empty")
	}
	var file Checked
	switch media := indicators.ImageType(data); {
	case media != "":
		file = Checked{Kind: Image, MediaType: media, Data: data}
	case bytes.HasPrefix(data, []byte("%PDF-")):
		file = Checked{Kind: PDF, MediaType: "application/pdf", Data: data}
	case slices.ContainsFunc(suffixes, func(suffix string) bool { return strings.HasSuffix(strings.ToLower(name), suffix) }):
		file = Checked{Kind: Text, MediaType: "text/plain", Data: data}
	default:
		return Checked{}, refuse.Invalidf("Attach an image (PNG, JPEG, GIF, WebP), a PDF, or a text file (CSV, TSV, .pine, .txt, " +
			".json, .md)")
	}
	most, called := Largest, file.Kind
	if file.Kind == Text {
		most, called = textMost, "text file"
	}
	if len(data) > most {
		return Checked{}, refuse.Invalidf("A %s is %s kB at most", called, pynum.GroupedInt(int64(most/1024)))
	}
	if file.Kind == Text {
		if !utf8.Valid(data) {
			return Checked{}, refuse.Invalidf("A text file is attached in UTF-8")
		}
		text := strings.TrimPrefix(string(data), "\ufeff")
		if strings.ContainsRune(text, 0) {
			return Checked{}, refuse.Invalidf("This file is not text: it holds NUL bytes")
		}
		cleaned := redact(text)
		file.Data = []byte(cleaned)
		file.Masked = strings.Count(cleaned, mask) - strings.Count(text, mask)
	}
	return file, nil
}

// Uploads are the files chosen and not sent yet, under a folder: each its bytes and what it is, an hour at most.
type Uploads struct {
	root   string
	clock  func() float64 // seconds since 1970
	redact func(string) string
	lock   sync.Mutex
}

// New is the uploads of a folder. redact cleans a text of secrets.
func New(root string, clock func() float64, redact func(string) string) *Uploads {
	return &Uploads{root: root, clock: clock, redact: redact}
}

func (u *Uploads) paths(id string) (content, described string, err error) {
	if !fileID.MatchString(id) {
		return "", "", unknown(id)
	}
	return filepath.Join(u.root, id+".bin"), filepath.Join(u.root, id+".json"), nil
}

// Stage checks a file chosen and keeps it until it is sent: what is said of it (never its bytes), with the keys id,
// name, type, media_type, size and masked.
func (u *Uploads) Stage(name string, data []byte) (*pyjson.Object, error) {
	name = SaidName(name)
	kept, err := Check(name, data, u.redact)
	if err != nil {
		return nil, err
	}
	u.lock.Lock()
	defer u.lock.Unlock()
	if _, err := u.prune(); err != nil {
		return nil, err
	}
	if len(u.staged()) >= MaxStaged {
		return nil, refuse.Invalidf("%d files wait to be sent at most: send them, or remove some", MaxStaged)
	}
	if err := os.MkdirAll(u.root, 0o755); err != nil { //nolint:gosec // as Python makes it
		return nil, err
	}
	var random [5]byte
	_, _ = rand.Read(random[:]) // never fails
	id := "f" + hex.EncodeToString(random[:])
	content, described, err := u.paths(id)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(content, kept.Data, 0o644); err != nil { //nolint:gosec // read by the services beside
		return nil, err
	}
	said := pyjson.Obj("id", id, "name", name, "type", kept.Kind, "media_type", kept.MediaType,
		"size", len(kept.Data), "masked", kept.Masked, "staged_at", u.clock())
	written, err := pyjson.Marshal(said, pyjson.Style{})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(described, written, 0o644); err != nil { //nolint:gosec // read by the services beside
		return nil, err
	}
	said.Delete("staged_at")
	return said, nil
}

// Describe is what is said of a staged file, or ErrUnknown once it is sent, removed or past its hour.
func (u *Uploads) Describe(id string) (*pyjson.Object, error) {
	_, described, err := u.paths(id)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(described)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, unknown(id)
	}
	if err != nil {
		return nil, err
	}
	value, err := pyjson.Unmarshal(content)
	said, is := value.(*pyjson.Object)
	if err != nil || !is {
		return nil, unknown(id)
	}
	at, _ := pyjson.Number(said.Get("staged_at"))
	if at < u.clock()-StagedSeconds {
		return nil, unknown(id)
	}
	said.Delete("staged_at")
	return said, nil
}

// Take hands a staged file over to the conversation it is sent in: it is no longer staged.
func (u *Uploads) Take(id string) (*pyjson.Object, []byte, error) {
	u.lock.Lock()
	defer u.lock.Unlock()
	said, err := u.Describe(id)
	if err != nil {
		return nil, nil, err
	}
	content, _, err := u.paths(id)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(content)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, unknown(id)
	}
	if err != nil {
		return nil, nil, err
	}
	return said, data, u.remove(id)
}

// Remove drops a staged file.
func (u *Uploads) Remove(id string) error {
	u.lock.Lock()
	defer u.lock.Unlock()
	return u.remove(id)
}

func (u *Uploads) remove(id string) error {
	content, described, err := u.paths(id)
	if err != nil {
		return err
	}
	found := false
	for _, path := range []string{content, described} {
		err := os.Remove(path)
		if err == nil {
			found = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if !found {
		return unknown(id)
	}
	return nil
}

func (u *Uploads) staged() []string {
	entries, err := os.ReadDir(u.root)
	if err != nil {
		return nil //nolint:nilerr // a folder that cannot be read holds none, as Python has it
	}
	var ids []string
	for _, entry := range entries {
		if id, is := strings.CutSuffix(entry.Name(), ".json"); is && fileID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// Prune removes the files staged more than an hour ago, and says how many.
func (u *Uploads) Prune() (int, error) {
	u.lock.Lock()
	defer u.lock.Unlock()
	return u.prune()
}

func (u *Uploads) prune() (int, error) {
	removed := 0
	for _, id := range u.staged() {
		_, err := u.Describe(id)
		if err == nil {
			continue
		}
		if !errors.Is(err, ErrUnknown) {
			return removed, err
		}
		if err := u.remove(id); err != nil && !errors.Is(err, ErrUnknown) {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
