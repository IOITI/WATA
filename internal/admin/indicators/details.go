package indicators

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// MaxFamily and MaxHow are how long a family and a How it works may be, in characters.
	MaxFamily = 40
	MaxHow    = 30_000
	// MaxPicture is how large a picture may be, in bytes.
	MaxPicture = 2 * 1024 * 1024
	// historyKept are the versions of a How it works its history gives.
	historyKept = 30
	// Operator is who wrote what was written from the pages.
	Operator = "operator"
	// cut is said where LuxAlgo's write-up was longer than a How it works may be.
	cut = "\n\n*Cut here: LuxAlgo's page has the rest.*"
	// luxAlgoImageHost is where LuxAlgo keeps its pictures: the console's policy lets the pages load them from it alone.
	luxAlgoImageHost = "luxalgo-production.s3.amazonaws.com"
)

var (
	scriptID         = regexp.MustCompile(`^[0-9a-f]{12}\n?$`)
	luxAlgoImagePath = regexp.MustCompile(`(?i)^/library/[A-Za-z0-9/_.-]{1,200}\.(?:png|jpe?g|webp|gif)$`)
	control          = regexp.MustCompile(`[\x00-\x1f\x7f]`)
)

// pictureFiles are the pictures kept, by the media type their first bytes say: the extension of the file of each.
var pictureFiles = []struct{ kind, extension string }{{"image/png", "png"}, {"image/jpeg", "jpg"}, {"image/webp", "webp"}}

// Details is what the pages say of a script beside its code, kept in the script's own folder beside its versions:
//
//	scripts/<id>/details.json     among the favourites or not, its family, its picture, its How it works
//	scripts/<id>/how/r0001.md     each version of its How it works, never written again
//	scripts/<id>/picture.png      its picture (PNG, JPEG or WebP), when it has one
//
// A deleted script's folder goes to the trash whole, these with it. Every write holds the scripts' lock: no script is
// deleted halfway through one, and none is made again by one.
type Details struct {
	scripts *pine.Scripts
	now     func() time.Time
}

// NewDetails are those of these scripts.
func NewDetails(scripts *pine.Scripts) *Details { return &Details{scripts: scripts, now: pytime.Now} }

func (d *Details) stamp() string { return pytime.ISOSeconds(d.now()) }

func noScript(id string) error { return refuse.NotFoundf("No script %s", pytext.Repr(id)) }

// folder is that of a script that is there, from a checked id.
func (d *Details) folder(id string) (string, error) {
	if !scriptID.MatchString(id) {
		return "", noScript(id)
	}
	folder := filepath.Join(d.scripts.Folder(), "scripts", id)
	if found, err := os.Stat(filepath.Join(folder, "script.json")); err != nil || !found.Mode().IsRegular() {
		return "", noScript(id)
	}
	return folder, nil
}

func readDetails(folder string) *pyjson.Object {
	content, _ := os.ReadFile(filepath.Join(folder, "details.json"))
	value, _ := pyjson.Unmarshal(content)
	if object, is := value.(*pyjson.Object); is {
		return object
	}
	return &pyjson.Object{}
}

// writeFile puts bytes in a file, whole or not at all.
func writeFile(path string, content []byte) error {
	partial := path + ".part"
	if err := os.WriteFile(partial, content, 0o644); err != nil { //nolint:gosec // as Python writes it
		return err
	}
	return os.Rename(partial, path)
}

// change makes a change to a script's details and writes them. The scripts are held by the caller.
func (d *Details) change(id string, do func(folder string, details *pyjson.Object) error) error {
	folder, err := d.folder(id)
	if err != nil {
		return err
	}
	details := readDetails(folder)
	if err := do(folder, details); err != nil {
		return err
	}
	content, err := pyjson.Marshal(details, pyjson.Style{Indent: 1, Unicode: true})
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(folder, "details.json"), content)
}

// changed makes a change under the scripts' lock, and gives what the pages read of the script since.
func (d *Details) changed(id string, do func(folder string, details *pyjson.Object) error) (*pyjson.Object, error) {
	if err := d.scripts.Hold(func() error { return d.change(id, do) }); err != nil {
		return nil, err
	}
	return d.Of(id)
}

// Of is what the pages read of a script beside its code: how without its text, which How gives.
func (d *Details) Of(id string) (*pyjson.Object, error) {
	folder, err := d.folder(id)
	if err != nil {
		return nil, err
	}
	details := readDetails(folder)
	var how any
	if kept := details.In("how"); pyjson.Truthy(kept) {
		said := &pyjson.Object{}
		for _, key := range []string{"revision", "by", "at", "from", "size"} {
			said.Set(key, kept.Get(key))
		}
		how = said
	}
	return pyjson.Obj("favourite", pyjson.Truthy(details.Get("favourite")), "family", details.Get("family"),
		"picture", details.Get("picture"), "luxalgo_picture", details.Get("luxalgo_picture"), "how", how), nil
}

func howFile(folder string, revision any) string {
	number, _ := pyjson.Whole(revision)
	return filepath.Join(folder, "how", fmt.Sprintf("r%04d.md", number))
}

func howText(folder string, revision any) string {
	content, err := os.ReadFile(howFile(folder, revision))
	if err != nil {
		return ""
	}
	return universal(string(content))
}

// universal is a text as Python reads a file's: every end of line a newline.
func universal(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// How is its How it works as it is now (text, revision, who, when, where from), nil while it has none.
func (d *Details) How(id string) (*pyjson.Object, error) {
	folder, err := d.folder(id)
	if err != nil {
		return nil, err
	}
	how := readDetails(folder).In("how")
	if how == nil || !pyjson.Truthy(how.Get("size")) {
		return nil, nil
	}
	return how.Clone().Set("text", howText(folder, how.Get("revision"))), nil
}

// History is its How it works as each save left it, the newest first, 30 at most.
func (d *Details) History(id string) ([]any, error) {
	folder, err := d.folder(id)
	if err != nil {
		return nil, err
	}
	versions := readDetails(folder).Objects("how_versions")
	versions = versions[max(0, len(versions)-historyKept):]
	history := make([]any, 0, len(versions))
	for _, entry := range slices.Backward(versions) {
		history = append(history, entry.Clone().Set("text", howText(folder, entry.Get("revision"))))
	}
	return history, nil
}

// Picture is where its picture is kept and its media type, "" while it has none.
func (d *Details) Picture(id string) (path, kind string, err error) {
	folder, err := d.folder(id)
	if err != nil {
		return "", "", err
	}
	picture := readDetails(folder).In("picture")
	if !pyjson.Truthy(picture) {
		return "", "", nil
	}
	path = filepath.Join(folder, filepath.Base(picture.Text("file")))
	if found, err := os.Stat(path); err != nil || !found.Mode().IsRegular() {
		return "", "", nil
	}
	return path, picture.Text("type"), nil
}

// SetFavourites puts scripts among the favourites, or takes them out: those that are not there are named with why.
func (d *Details) SetFavourites(ids []string, favourite bool) (*pyjson.Object, error) {
	changed, kept := []any{}, []any{}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		_, err := d.changed(id, func(_ string, details *pyjson.Object) error {
			details.Set("favourite", favourite)
			return nil
		})
		switch {
		case refuse.Is(err, refuse.NotFound):
			kept = append(kept, pyjson.Obj("id", id, "reason", "No such script: deleted, or never made"))
		case err != nil:
			return nil, err
		default:
			changed = append(changed, id)
		}
	}
	return pyjson.Obj("changed", changed, "kept", kept), nil
}

// checkedFamily is a family as it is kept: its words, one space apart; "" for none.
func checkedFamily(family any) (string, error) {
	label := ""
	if pyjson.Truthy(family) {
		label = strings.Join(pytext.Fields(pytext.Str(family)), " ")
	}
	if control.MatchString(label) {
		return "", refuse.Invalidf("A family is a short name, on one line")
	}
	if pytext.Len(label) > MaxFamily {
		return "", refuse.Invalidf("A family is %d characters at most", MaxFamily)
	}
	return label, nil
}

// SetFamily names the family of a script, or takes it away with nil or nothing but spaces.
func (d *Details) SetFamily(id string, family any, by string) (*pyjson.Object, error) {
	label, err := checkedFamily(family)
	if err != nil {
		return nil, err
	}
	return d.changed(id, func(_ string, details *pyjson.Object) error {
		var kept any
		if label != "" {
			kept = label
		}
		details.Set("family", kept)
		details.Set("family_set", pyjson.Obj("by", by, "at", d.stamp()))
		return nil
	})
}

// saveHow is SaveHow with the scripts held by the caller.
func (d *Details) saveHow(id, text string, revision int64, by string, from *pyjson.Object) (*pyjson.Object, error) {
	text = pytext.Strip(strings.ReplaceAll(text, "\r\n", "\n"))
	if pytext.Len(text) > MaxHow {
		return nil, refuse.Invalidf("A How it works is 30,000 characters at most")
	}
	var saved *pyjson.Object
	err := d.change(id, func(folder string, details *pyjson.Object) error {
		current, _ := pyjson.Whole(details.In("how").Get("revision"))
		if revision != current {
			return refuse.NotPossiblef("Its How it works was saved meanwhile (revision %d, you started from %d): read it again",
				current, revision)
		}
		number := current + 1
		if err := os.Mkdir(filepath.Join(folder, "how"), 0o777); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if err := writeFile(howFile(folder, number), []byte(text)); err != nil {
			return err
		}
		var source any
		if from != nil {
			source = from
		}
		saved = pyjson.Obj("revision", number, "by", by, "at", d.stamp(), "from", source, "size", pytext.Len(text))
		details.Set("how", saved)
		details.Set("how_versions", append(slices.Clip(details.List("how_versions")), saved.Clone()))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved.Clone().Set("text", text), nil
}

// SaveHow keeps a new version of a script's How it works (Markdown; empty: it has none), from the revision its writer
// read (0 while it had none): refused when another was saved meanwhile, rather than lost.
func (d *Details) SaveHow(id, text string, revision int64, by string) (saved *pyjson.Object, err error) {
	err = d.scripts.Hold(func() error {
		saved, err = d.saveHow(id, text, revision, by, nil)
		return err
	})
	return saved, err
}

// SetPicture keeps a script's picture: a PNG, JPEG or WebP image of 2 MB at most, known by its first bytes.
func (d *Details) SetPicture(id string, data []byte, by string) (*pyjson.Object, error) {
	kind, extension := ImageType(data), ""
	for _, one := range pictureFiles {
		if one.kind == kind {
			extension = one.extension
		}
	}
	if extension == "" {
		return nil, refuse.Invalidf("A picture is a PNG, JPEG or WebP image")
	}
	if len(data) > MaxPicture {
		return nil, refuse.Invalidf("A picture is %d MB at most", MaxPicture/(1024*1024))
	}
	name := "picture." + extension
	return d.changed(id, func(folder string, details *pyjson.Object) error {
		if err := writeFile(filepath.Join(folder, name), data); err != nil {
			return err
		}
		for _, one := range pictureFiles {
			if other := "picture." + one.extension; other != name {
				if err := os.Remove(filepath.Join(folder, other)); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
		}
		details.Set("picture", pyjson.Obj("file", name, "type", kind, "size", len(data), "by", by, "at", d.stamp()))
		return nil
	})
}

// DropPicture takes a script's own picture away.
func (d *Details) DropPicture(id string) (*pyjson.Object, error) {
	return d.changed(id, func(folder string, details *pyjson.Object) error {
		picture := details.In("picture")
		details.Delete("picture")
		if !pyjson.Truthy(picture) {
			return nil
		}
		err := os.Remove(filepath.Join(folder, filepath.Base(picture.Text("file"))))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	})
}

// shownPicture is LuxAlgo's picture of an indicator when it is one the pages may show: on its image host, under its
// Library. nil for any other.
func shownPicture(given any) any {
	address, is := given.(string)
	if !is || pytext.Len(address) > 400 {
		return nil
	}
	// As Python's urlparse reads an address.
	read := strings.TrimLeftFunc(address, func(r rune) bool { return r <= ' ' })
	read = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(read)
	scheme, rest, found := strings.Cut(read, ":")
	if !found || !strings.EqualFold(scheme, "https") || !strings.HasPrefix(rest, "//") {
		return nil
	}
	rest = rest[2:]
	end := strings.IndexAny(rest, "/?#")
	if end < 0 || rest[:end] != luxAlgoImageHost {
		return nil
	}
	path, fragment, _ := strings.Cut(rest[end:], "#")
	path, query, _ := strings.Cut(path, "?")
	if fragment != "" || query != "" {
		return nil
	}
	last := strings.LastIndexByte(path, '/')
	if at := strings.IndexByte(path[max(last, 0):], ';'); at >= 0 {
		path = path[:max(last, 0)+at]
	}
	if !luxAlgoImagePath.MatchString(path) {
		return nil
	}
	return address
}

// SetLuxAlgoPicture keeps LuxAlgo's picture of the indicator a script was taken from, shown while it has none of its own.
func (d *Details) SetLuxAlgoPicture(id string, address any) (*pyjson.Object, error) {
	return d.changed(id, func(_ string, details *pyjson.Object) error {
		details.Set("luxalgo_picture", shownPicture(address))
		return nil
	})
}

// Carry gives a copy of a script its family, its How it works (its first version there) and its pictures; not its star.
func (d *Details) Carry(from, to, by string) error {
	return d.scripts.Hold(func() error {
		source, err := d.folder(from)
		if err != nil {
			return err
		}
		found := readDetails(source)
		how := found.In("how")
		text := ""
		if how != nil && pyjson.Truthy(how.Get("size")) {
			text = howText(source, how.Get("revision"))
		}
		picture := found.In("picture")
		err = d.change(to, func(folder string, details *pyjson.Object) error {
			details.Set("family", found.Get("family"))
			details.Set("luxalgo_picture", found.Get("luxalgo_picture"))
			if !pyjson.Truthy(picture) {
				return nil
			}
			name := filepath.Base(picture.Text("file"))
			content, err := os.ReadFile(filepath.Join(source, name))
			if errors.Is(err, os.ErrNotExist) {
				return nil
			} else if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(folder, name), content, 0o644); err != nil { //nolint:gosec // as Python writes it
				return err
			}
			details.Set("picture", picture.Clone().Set("by", by).Set("at", d.stamp()))
			return nil
		})
		if err != nil || text == "" {
			return err
		}
		origin := pyjson.Obj("script", from)
		if before := how.In("from"); before != nil {
			for key, value := range before.All() {
				origin.Set(key, value)
			}
		}
		_, err = d.saveHow(to, text, 0, by, origin)
		return err
	})
}

// quoted is a text as Python's urllib.parse.quote writes it in an address.
func quoted(text string) string {
	var written strings.Builder
	for _, b := range []byte(text) {
		if r := rune(b); b < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_.-~/", r)) {
			written.WriteByte(b)
		} else {
			fmt.Fprintf(&written, "%%%02X", b)
		}
	}
	return written.String()
}

// pictureAddress is where the pages load a script's picture: its own (its time in the address, so that a new one is
// loaded), else LuxAlgo's; nil while it has neither.
func pictureAddress(id string, found *pyjson.Object) any {
	if picture := found.In("picture"); pyjson.Truthy(picture) {
		at := ""
		if value := picture.Get("at"); pyjson.Truthy(value) {
			at = pytext.Str(value)
		}
		return "/api/ta/scripts/" + id + "/picture?v=" + quoted(at)
	}
	return found.Get("luxalgo_picture")
}

// With adds to a script as the pages read it its star, family, picture and How it works, without its text.
func (d *Details) With(shown *pyjson.Object) (*pyjson.Object, error) {
	if d == nil {
		return shown, nil
	}
	id := shown.Text("id")
	found, err := d.Of(id)
	if refuse.Is(err, refuse.NotFound) {
		return shown, nil
	} else if err != nil {
		return nil, err
	}
	return shown.Set("favourite", found.Get("favourite")).Set("family", found.Get("family")).
		Set("picture", pictureAddress(id, found)).Set("own_picture", found.Get("picture") != nil).Set("how", found.Get("how")), nil
}

// LuxAlgo reads LuxAlgo's answers to a tool. It refuses with refuse.NotFound what LuxAlgo does not know, and with
// refuse.NotPossible what it does not do.
type LuxAlgo interface {
	Read(ctx context.Context, tool string, arguments *pyjson.Object) (any, error)
}

// FromLuxAlgo keeps LuxAlgo's write-up, family and picture of the indicator a script was taken from as the script's: its
// How it works and its family only where it has none, unless replace; LuxAlgo's picture shown while it has none of its
// own. It gives what it filled: how, family, picture.
func (d *Details) FromLuxAlgo(ctx context.Context, lux LuxAlgo, id, slug, by string, replace bool) ([]any, error) {
	answer, err := lux.Read(ctx, "library_get_indicator", pyjson.Obj("slug", slug))
	if err != nil {
		return nil, err
	}
	found, is := answer.(*pyjson.Object)
	if !is {
		return nil, refuse.Invalidf("LuxAlgo said nothing of %s", slug)
	}
	key := found.Get("family")
	var family any
	if listed, err := lux.Read(ctx, "library_list_families", nil); err == nil {
		object, _ := listed.(*pyjson.Object)
		for _, entry := range object.Objects("families") {
			if pyjson.Equal(entry.Get("key"), key) {
				family = entry.Get("name")
			}
		}
	}
	if !pyjson.Truthy(family) {
		family = nil
		if pyjson.Truthy(key) {
			family = capitalized(strings.ReplaceAll(pytext.Str(key), "-", " "))
		}
	}
	markdown := ""
	if body := found.Get("body_markdown"); pyjson.Truthy(body) {
		markdown = pytext.Strip(pytext.Str(body))
	}
	if pytext.Len(markdown) > MaxHow {
		markdown = pytext.Head(markdown, MaxHow-pytext.Len(cut)) + cut
	}
	now, err := d.Of(id)
	if err != nil {
		return nil, err
	}
	how := now.In("how")
	filled := []any{}
	if markdown != "" && (replace || how == nil || !pyjson.Truthy(how.Get("size"))) {
		source := pyjson.Obj("provider", luxAlgo, "slug", slug, "url", strings.Replace(libraryPage, "%s", slug, 1))
		var revision int64
		if how != nil {
			revision, _ = pyjson.Whole(how.Get("revision"))
		}
		err := d.scripts.Hold(func() error {
			_, err := d.saveHow(id, markdown, revision, by, source)
			return err
		})
		if err != nil {
			return nil, err
		}
		filled = append(filled, "how")
	}
	if family != nil && (replace || !pyjson.Truthy(now.Get("family"))) {
		if _, err := d.SetFamily(id, pytext.Head(pytext.Str(family), MaxFamily), by); err != nil {
			return nil, err
		}
		filled = append(filled, "family")
	}
	if address := found.Get("image_url"); shownPicture(address) != nil {
		if _, err := d.SetLuxAlgoPicture(id, address); err != nil {
			return nil, err
		}
		filled = append(filled, "picture")
	}
	return filled, nil
}

// capitalized is Python's str.capitalize.
func capitalized(text string) string {
	for i, r := range text {
		if i == 0 {
			return string(unicode.ToTitle(r)) + pytext.Lower(text[len(string(r)):])
		}
	}
	return text
}
