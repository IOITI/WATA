package pine

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	maxScripts        = 500
	maxDescription    = 500
	maxWorkspaceBytes = 1024 * 1024
)

var workspacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Script is a Pine script, as WATA keeps it.
type Script struct {
	ID, Name, Description string
	Facts
	Version              int
	Versions             []Version
	CreatedAt, UpdatedAt string
	MadeBy               string // who made it through an agent; "" for the operator
	Source               string // of its current version; "" in a list of scripts
}

// Version is a script as it was saved once.
type Version struct {
	Number  int
	SavedAt string
	Size    int // in bytes
	SHA256  string
	MadeBy  string // who saved it through an agent; "" for the operator
}

// Object is the version as script.json has it.
func (v Version) Object() *pyjson.Object {
	object := pyjson.Obj("number", v.Number, "saved_at", v.SavedAt, "size", v.Size, "sha256", v.SHA256)
	if v.MadeBy != "" {
		object.Set("made_by", v.MadeBy)
	}
	return object
}

// Scripts are the scripts and the layouts of charts of a folder. They may be read and written by several goroutines.
type Scripts struct {
	folder string
	mu     sync.Mutex // held by who writes
	now    func() time.Time
	id     func() string
}

// NewScripts are the scripts of the Technical Analysis folder.
func NewScripts(folder string) *Scripts {
	return &Scripts{folder: folder, now: pytime.Now, id: newID}
}

func newID() string {
	random := make([]byte, 6)
	rand.Read(random)
	return hex.EncodeToString(random)
}

// Folder is where they are: the signal rules are kept there too, and what the admin says of the scripts.
func (s *Scripts) Folder() string { return s.folder }

// Hold keeps the scripts and their rules as they are while do reads them and writes: nothing else does meanwhile. What
// writes the scripts itself (Create, Save, Delete, Rules.Write) waits for it, and is not to be called by do.
func (s *Scripts) Hold(do func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return do()
}

func (s *Scripts) stamp() string { return pytime.ISOSeconds(s.now()) }

// at is the folder of a script. An id is checked before it makes a path.
func (s *Scripts) at(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", noScript(id)
	}
	return filepath.Join(s.folder, "scripts", id), nil
}

func noScript(id string) error { return notFound("No script %s", pytext.Repr(id)) }

// meta is the script.json of a script.
func (s *Scripts) meta(id string) (*pyjson.Object, error) {
	folder, err := s.at(id)
	if err != nil {
		return nil, err
	}
	meta := readObject(filepath.Join(folder, "script.json"))
	if meta == nil {
		return nil, noScript(id)
	}
	return meta, nil
}

// readObject is the object a file holds; nil when it holds none, or cannot be read.
func readObject(path string) *pyjson.Object {
	content, _ := os.ReadFile(path)
	value, _ := pyjson.Unmarshal(content)
	object, _ := value.(*pyjson.Object)
	return object
}

func (s *Scripts) ids() []string {
	var ids []string
	entries, _ := os.ReadDir(filepath.Join(s.folder, "scripts")) // which is not there before the first script
	for _, entry := range entries {
		if idPattern.MatchString(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	return ids
}

// All are the scripts without their sources, the last saved first.
func (s *Scripts) All() []Script {
	var all []Script
	for _, id := range s.ids() {
		if meta, err := s.meta(id); err == nil {
			all = append(all, scriptOf(meta))
		}
	}
	slices.SortStableFunc(all, func(a, b Script) int { return cmp.Compare(b.UpdatedAt, a.UpdatedAt) })
	return all
}

func scriptOf(meta *pyjson.Object) Script {
	text := func(of *pyjson.Object, key string) string {
		found, _ := of.Get(key).(string)
		return found
	}
	number := func(of *pyjson.Object, key string) int {
		found, _ := pyjson.Whole(of.Get(key))
		return int(found)
	}
	script := Script{
		ID: text(meta, "id"), Name: text(meta, "name"), Description: text(meta, "description"),
		Facts: Facts{
			PineVersion: number(meta, "pine_version"), Kind: Kind(text(meta, "kind")), LibraryName: text(meta, "library_name"),
		},
		Version:   number(meta, "version"),
		CreatedAt: text(meta, "created_at"), UpdatedAt: text(meta, "updated_at"), MadeBy: text(meta, "made_by"),
	}
	for one := range each(meta, "imports") {
		script.Imports = append(script.Imports, Import{text(one, "user"), text(one, "name"), number(one, "version"), text(one, "alias")})
	}
	for one := range each(meta, "versions") {
		script.Versions = append(script.Versions, Version{
			number(one, "number"), text(one, "saved_at"), number(one, "size"), text(one, "sha256"), text(one, "made_by"),
		})
	}
	return script
}

// Object is the script as the admin's answers have it, its source left to who gives one.
func (s Script) Object() *pyjson.Object {
	return pyjson.Obj("id", s.ID, "name", s.Name, "kind", string(s.Kind), "description", s.Description,
		"pine_version", s.PineVersion, "library_name", pyjson.TextOrNull(s.LibraryName), "imports", objects(s.Imports),
		"version", s.Version, "versions", objects(s.Versions), "created_at", s.CreatedAt, "updated_at", s.UpdatedAt,
		"made_by", pyjson.TextOrNull(s.MadeBy))
}

// version is one of those the script has.
func (s Script) version(number int) (Version, bool) {
	for _, version := range s.Versions {
		if version.Number == number {
			return version, true
		}
	}
	return Version{}, false
}

// Script is a script with the source of its current version.
func (s *Scripts) Script(id string) (Script, error) {
	meta, err := s.meta(id)
	if err != nil {
		return Script{}, err
	}
	script := scriptOf(meta)
	script.Source, err = s.Source(id, script.Version)
	return script, err
}

// Source is the source of a version of a script, its lines ended as Python reads them, by \n alone.
func (s *Scripts) Source(id string, version int) (string, error) {
	if version < 1 {
		return "", notFound("No version %d", version)
	}
	folder, err := s.at(id)
	if err != nil {
		return "", err
	}
	content, err := os.ReadFile(filepath.Join(folder, versionFile(version)))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", notFound("No version %d of script %s", version, pytext.Repr(id))
	case err != nil:
		return "", err
	case !utf8.Valid(content):
		return "", fmt.Errorf("version %d of script %s is no UTF-8", version, id)
	}
	return linesEnded.Replace(string(content)), nil
}

// isKept says whether a pin is of a version as its file holds it: one kept with Windows line ends was given the fingerprint
// of those, and is the script it was.
func (s *Scripts) isKept(pin Pin) bool {
	folder, err := s.at(pin.ID)
	if err != nil {
		return false
	}
	content, err := os.ReadFile(filepath.Join(folder, versionFile(pin.Version)))
	return err == nil && digest(string(content)) == pin.SHA256
}

func versionFile(version int) string { return fmt.Sprintf("v%04d.pine", version) }

var linesEnded = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// Version is a version of a script, and its source.
func (s *Scripts) Version(id string, number int) (Version, string, error) {
	meta, err := s.meta(id)
	if err != nil {
		return Version{}, "", err
	}
	version, is := scriptOf(meta).version(number)
	if !is {
		return Version{}, "", notFound("No version %d of script %s", number, pytext.Repr(id))
	}
	source, err := s.Source(id, number)
	return version, source, err
}

// Library is the library that declares itself by that name, with its current source.
func (s *Scripts) Library(name string) (Script, error) {
	for _, script := range s.All() {
		if script.Kind == Library && script.LibraryName == name {
			var err error
			script.Source, err = s.Source(script.ID, script.Version)
			return script, err
		}
	}
	return Script{}, notFound("No library named %s", pytext.Repr(name))
}

// Importers are the names of the scripts whose current version imports the library of that name.
func (s *Scripts) Importers(library string) []string {
	var names []string
	for _, script := range s.All() {
		if slices.ContainsFunc(script.Imports, func(one Import) bool { return one.Name == library }) {
			names = append(names, script.Name)
		}
	}
	return names
}

// CountMadeBy is how many scripts an agent has.
func (s *Scripts) CountMadeBy(agent string) int {
	count := 0
	for _, script := range s.All() {
		if script.MadeBy == agent {
			count++
		}
	}
	return count
}

// checkName reads the name given to a script.
func checkName(name string) (string, error) {
	name = strings.Join(pytext.Fields(name), " ")
	if name == "" {
		return "", invalid("A script needs a name")
	}
	if pytext.Len(name) > maxName {
		return "", invalid("A name is %d characters at most", maxName)
	}
	return name, nil
}

func checkDescription(description string) (string, error) {
	description = pytext.Strip(description)
	if pytext.Len(description) > maxDescription {
		return "", invalid("A description is %d characters at most", maxDescription)
	}
	return description, nil
}

// checkUnique refuses a name another script has, or a library's.
func (s *Scripts) checkUnique(name, library, except string) error {
	for _, script := range s.All() {
		switch {
		case script.ID == except:
		case sameName(script.Name, name):
			return conflict("A script named %s already exists", pytext.Repr(script.Name))
		case library != "" && script.Kind == Library && script.LibraryName == library:
			return conflict("A library named %s already exists: %s", pytext.Repr(library), pytext.Repr(script.Name))
		}
	}
	return nil
}

// sameName says whether two names are one but for their capitals.
func sameName(a, b string) bool { return pytext.Fold(a) == pytext.Fold(b) }

// Draft is a script to be made.
type Draft struct {
	Name, Description, Source string
	// MadeBy is the agent it will belong to; "" for one of the operator's.
	MadeBy string
	// WrittenBy marks its first version alone: a script of the operator's that an agent wrote.
	WrittenBy string
}

// Create keeps a new script, its lines ended as those read back are: its size and its fingerprint are of what is read.
func (s *Scripts) Create(draft Draft) (Script, error) {
	draft.Source = linesEnded.Replace(draft.Source)
	name, err := checkName(draft.Name)
	if err != nil {
		return Script{}, err
	}
	description, err := checkDescription(draft.Description)
	if err != nil {
		return Script{}, err
	}
	facts, err := ReadFacts(draft.Source)
	if err != nil {
		return Script{}, err
	}
	id := s.id()
	err = s.Hold(func() error {
		if len(s.ids()) >= maxScripts {
			return invalid("WATA keeps %d scripts at most: delete one first", maxScripts)
		}
		if err := s.checkUnique(name, facts.LibraryName, ""); err != nil {
			return err
		}
		folder, err := s.at(id)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(folder), 0o777); err != nil {
			return err
		}
		if err := os.Mkdir(folder, 0o777); err != nil {
			return err
		}
		now := s.stamp()
		meta := pyjson.Obj("id", id, "name", name, "description", description)
		facts.set(meta)
		meta.Set("version", 1)
		meta.Set("versions", []*pyjson.Object{s.newVersion(1, draft.Source, cmp.Or(draft.WrittenBy, draft.MadeBy)).Object()})
		meta.Set("created_at", now).Set("updated_at", now)
		if draft.MadeBy != "" {
			meta.Set("made_by", draft.MadeBy)
		}
		if err := write(filepath.Join(folder, versionFile(1)), []byte(draft.Source)); err != nil {
			return err
		}
		return writeObject(filepath.Join(folder, "script.json"), meta)
	})
	if err != nil {
		return Script{}, err
	}
	return s.Script(id)
}

func (s *Scripts) newVersion(number int, source, madeBy string) Version {
	return Version{number, s.stamp(), len(source), digest(source), madeBy}
}

func digest(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

// Change is what is saved of a script; nil for what stays as it is.
type Change struct {
	Source, Name, Description *string
	MadeBy                    string // who saves it through an agent
}

// Save changes a script: a source that differs makes a new version of it. base is the version the change was made on:
// when another was saved meanwhile, the change is refused rather than that one lost.
func (s *Scripts) Save(id string, base int, change Change) (Script, error) {
	if change.Source != nil {
		change.Source = new(linesEnded.Replace(*change.Source))
	}
	err := s.Hold(func() error {
		meta, err := s.meta(id)
		if err != nil {
			return err
		}
		script := scriptOf(meta)
		if base != script.Version {
			return conflict("The script was saved meanwhile (version %d, not %d): reload it, or save yours as a copy", script.Version, base)
		}
		updated := meta.Clone()
		if change.Name != nil {
			if script.Name, err = checkName(*change.Name); err != nil {
				return err
			}
			updated.Set("name", script.Name)
		}
		if change.Description != nil {
			description, err := checkDescription(*change.Description)
			if err != nil {
				return err
			}
			updated.Set("description", description)
		}
		newSource := false
		if change.Source != nil {
			source, err := s.Source(id, script.Version)
			if err != nil {
				return err
			}
			newSource = *change.Source != source
		}
		if newSource {
			if script.Facts, err = ReadFacts(*change.Source); err != nil {
				return err
			}
			script.Facts.set(updated)
		}
		if err := s.checkUnique(script.Name, script.LibraryName, id); err != nil {
			return err
		}
		folder, err := s.at(id)
		if err != nil {
			return err
		}
		if newSource {
			number := script.Version + 1
			if err := write(filepath.Join(folder, versionFile(number)), []byte(*change.Source)); err != nil {
				return err
			}
			versions := meta.List("versions")
			updated.Set("version", number)
			updated.Set("versions", append(slices.Clone(versions), s.newVersion(number, *change.Source, change.MadeBy).Object()))
		}
		if pyjson.Equal(updated, meta) {
			return nil
		}
		return writeObject(filepath.Join(folder, "script.json"), updated.Set("updated_at", s.stamp()))
	})
	if err != nil {
		return Script{}, err
	}
	return s.Script(id)
}

// Duplicate makes a script of the current version of another, under a name of its own.
func (s *Scripts) Duplicate(id, name string) (Script, error) {
	script, err := s.Script(id)
	if err != nil {
		return Script{}, err
	}
	if script.Kind == Library {
		return Script{}, invalid("A library is known by the name it declares: a copy would share it")
	}
	return s.Create(Draft{Name: name, Source: script.Source, Description: script.Description})
}

// Delete moves a script to the trash, unless something still uses it: a script that imports the library, or what users
// names, asked while nothing else writes.
func (s *Scripts) Delete(id string, users func(Script) ([]string, error)) error {
	return s.Hold(func() error {
		meta, err := s.meta(id)
		if err != nil {
			return err
		}
		script := scriptOf(meta)
		var using []string
		if script.Kind == Library {
			for _, name := range s.Importers(script.LibraryName) {
				using = append(using, "the script "+pytext.Repr(name))
			}
		}
		if users != nil {
			more, err := users(script)
			if err != nil {
				return err
			}
			using = append(using, more...)
		}
		if len(using) > 0 {
			return conflict("%s is used by %s", pytext.Repr(script.Name), strings.Join(using, ", "))
		}
		folder, err := s.at(id)
		if err != nil {
			return err
		}
		trash := filepath.Join(s.folder, "trash")
		if err := os.MkdirAll(trash, 0o777); err != nil {
			return err
		}
		return os.Rename(folder, filepath.Join(trash, id+"-"+s.now().Format("20060102-150405")))
	})
}

// workspace is the file of a chart's layout.
func (s *Scripts) workspace(key string) (string, error) {
	if !workspacePattern.MatchString(key) {
		return "", invalid("A layout key is up to 64 lower-case letters, digits, '-' or '_'")
	}
	return filepath.Join(s.folder, "workspaces", key+".json"), nil
}

// Workspace is the layout of a chart, as Vela wrote it; it is false when none was kept.
func (s *Scripts) Workspace(key string) (string, bool, error) {
	path, err := s.workspace(key)
	if err != nil {
		return "", false, err
	}
	layout, kept := readObject(path).Get("value").(string)
	return layout, kept, nil
}

// SaveWorkspace keeps the layout of a chart.
func (s *Scripts) SaveWorkspace(key, layout string) error {
	if len(layout) > maxWorkspaceBytes {
		return invalid("A layout is %d KB at most", maxWorkspaceBytes/1024)
	}
	path, err := s.workspace(key)
	if err != nil {
		return err
	}
	return s.Hold(func() error {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return err
		}
		return writeObject(path, pyjson.Obj("value", layout, "saved_at", s.stamp()))
	})
}

func writeObject(path string, object *pyjson.Object) error {
	content, err := pyjson.Marshal(object, pyjson.Style{Indent: 2})
	if err != nil {
		return err
	}
	return write(path, content)
}

// write puts a file in its place whole: whoever reads it meanwhile reads the one of before.
func write(path string, content []byte) error {
	partial := path + ".part"
	if err := os.WriteFile(partial, content, 0o666); err != nil {
		return err
	}
	return os.Rename(partial, path)
}
