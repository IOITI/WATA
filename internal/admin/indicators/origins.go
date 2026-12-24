package indicators

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	luxAlgo     = "luxalgo"
	libraryPage = "https://www.luxalgo.com/library/indicator/%s/"
	headerLines = 20 // what is read of a script's header
)

// space is Python's \s: more than Go's.
const space = `[\t\n\v\f\r \x1c-\x1f\x{85}\p{Z}]`

var luxAlgoMark = regexp.MustCompile(`(?im)^` + space + `*//.*©` + space + `*LuxAlgo`)

// Origins are where scripts came from, kept beside them in origins.json and never in them. A script with no record whose
// header says © LuxAlgo is said to be derived from LuxAlgo all the same: a copy saved under another name.
type Origins struct {
	path string
	now  func() time.Time

	mu      sync.Mutex // held over the file
	headers sync.Map   // a script's version -> what its header says (a *pyjson.Object, nil for nothing), read once
}

// NewOrigins are those of a Technical Analysis folder.
func NewOrigins(folder string) *Origins {
	return &Origins{path: filepath.Join(folder, "origins.json"), now: pytime.Now}
}

// LuxAlgoOrigin is the origin of an indicator taken from LuxAlgo's Library, from its source as LuxAlgo gives it: its
// slug, name, chart_url, licence and owner. by is the operator, or agent:<conversation>; nil when not said.
func (o *Origins) LuxAlgoOrigin(found *pyjson.Object, by any) *pyjson.Object {
	slug := pytext.Str(found.Get("slug"))
	return pyjson.Obj("provider", luxAlgo, "slug", found.Get("slug"), "name", found.Get("name"),
		"url", strings.Replace(libraryPage, "%s", slug, 1), "chart_url", found.Get("chart_url"),
		"licence", found.Get("licence"), "owner", found.Get("owner"),
		"taken_at", o.now().UTC().Format(pytime.Zulu), "by", by)
}

// NeedsLicenceCheck says whether taking live a rule whose script has this origin asks the operator to say they checked
// its licence, and which: a non-commercial one of LuxAlgo's, or one its header did not let WATA read.
func NeedsLicenceCheck(origin *pyjson.Object) (licence string, needed bool) {
	if origin == nil || origin.Get("provider") != luxAlgo {
		return "", false
	}
	licence = UnreadLicence
	if said := origin.Get("licence"); pyjson.Truthy(said) {
		licence = pytext.Str(said)
	}
	return licence, licence == UnreadLicence || nonCommercial.MatchString(licence)
}

// derivedFromHeader is the origin of a script whose header says © LuxAlgo, nil for any other.
func derivedFromHeader(source string) *pyjson.Object {
	lines := pytext.SplitLines(source)
	head := strings.Join(lines[:min(len(lines), headerLines)], "\n")
	if !luxAlgoMark.MatchString(head) {
		return nil
	}
	licence, owner := LicenceOf(head)
	return pyjson.Obj("provider", luxAlgo, "derived", true, "licence", licence, "owner", pyjson.OrNull(owner))
}

func (o *Origins) read() *pyjson.Object {
	object, err := jsonfile.Object(o.path)
	if err != nil {
		return &pyjson.Object{}
	}
	return object
}

// All are the origins recorded, by the id of their script.
func (o *Origins) All() *pyjson.Object {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.read()
}

// Get is the origin recorded of a script, nil when none is.
func (o *Origins) Get(id string) *pyjson.Object {
	return o.All().In(id)
}

// Record keeps where a script came from.
func (o *Origins) Record(id string, origin *pyjson.Object) error {
	if !scriptID.MatchString(id) {
		return noScript(id)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	origins := o.read().Set(id, origin)
	if err := os.MkdirAll(filepath.Dir(o.path), 0o777); err != nil {
		return err
	}
	return jsonfile.Write(o.path, origins, pyjson.Style{Indent: 1, Unicode: true})
}

// Carry gives a script made from another (a proposal applied) the origin of the one it came from, if it had one.
func (o *Origins) Carry(from, to string) error {
	origin := o.Get(from)
	if !pyjson.Truthy(origin) {
		return nil
	}
	return o.Record(to, origin.Clone().Set("from_script", from))
}

// Of is the origin of a script: the one recorded, else what its header says, read once per version by source. nil when
// neither says, or source cannot give it.
func (o *Origins) Of(id string, version int, source func() (string, error)) *pyjson.Object {
	if recorded := o.Get(id); recorded != nil {
		return recorded
	}
	type key struct {
		id      string
		version int
	}
	of := key{id, version}
	if known, is := o.headers.Load(of); is {
		found, _ := known.(*pyjson.Object)
		return found
	}
	var derived *pyjson.Object
	if text, err := source(); err == nil {
		derived = derivedFromHeader(text)
	}
	known, _ := o.headers.LoadOrStore(of, derived)
	found, _ := known.(*pyjson.Object)
	return found
}

// With adds to a script as the pages read it where it came from, when that is known. scripts gives the source of a script
// listed without it.
func (o *Origins) With(scripts *pine.Scripts, shown *pyjson.Object) *pyjson.Object {
	if o == nil {
		return shown
	}
	id, version := shown.Text("id"), 0
	if number, is := pyjson.Whole(shown.Get("version")); is {
		version = int(number)
	}
	origin := o.Of(id, version, func() (string, error) {
		if shown.Has("source") {
			return shown.Text("source"), nil
		}
		return scripts.Source(id, version)
	})
	if pyjson.Truthy(origin) {
		shown.Set("origin", origin)
	}
	return shown
}
