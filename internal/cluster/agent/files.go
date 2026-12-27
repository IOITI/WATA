package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/mirror"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pause"
)

// The leader's files, which a server that follows it holds too.

const (
	// setWithin is how long the copy of a set may take: the history's first one is some gigabytes.
	setWithin = time.Hour
	// leadsSoon is when a server is asked again for its files, which said that it does not lead yet.
	leadsSoon = time.Second
)

type file struct {
	Path string `json:"path"`
}

// held is what this server has of a set of files, kept from one start to the next.
type held struct {
	Whole bool   `json:"whole"`           // it had all of them once
	From  string `json:"from"`            // whose they are: this server's own, once it led
	Lacks string `json:"lacks,omitempty"` // whose copy it did not come to the end of: it may lack some of them, for as long as it does not
}

// all says whether what this server has not is what there is no more: what it never had is not to be removed anywhere on its word.
func (h held) all() bool { return h.Whole && h.Lacks == "" }

func (h held) lacks(leader string) held { h.Lacks = leader; return h }

func (h held) begins(leader string) held {
	if h.From != leader {
		return h.lacks(leader)
	}
	return h
}

// ends is what it has once all that the leader has is copied. What it had before is still there where the leader has not all.
func (h held) ends(leader string, all bool) held { return held{Whole: h.Whole || all, From: leader} }

func (h held) leads(name string) held { h.From = name; return h }

const (
	// takeoverLasts is at most what passes between the last copy and the moment that this server leads, if all was well before.
	takeoverLasts = time.Minute

	heldFile = "files.json"
	// asideFolder is where a server keeps what it had of its own as it begins to follow another: what it wrote last, before it ended,
	// may be nowhere else. A folder for each lead, the newest two.
	asideFolder = "aside"
)

// heldIn reads what a server has. One that cannot say it has nothing whole.
func heldIn(folder string) map[string]held {
	var all map[string]held
	if text, err := os.ReadFile(filepath.Join(folder, heldFile)); err != nil || json.Unmarshal(text, &all) != nil || all == nil {
		return map[string]held{}
	}
	return all
}

func keepsHeld(folder string, all map[string]held) error {
	text, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return puts(filepath.Join(folder, heldFile), text)
}

// holdsAll writes down that all of the files are this server's: the cluster begins with them.
func holdsAll(folder, name string) error {
	all := map[string]held{}
	for _, set := range mirror.Sets {
		all[set.Name] = held{Whole: true, From: name}
	}
	return keepsHeld(folder, all)
}

func (a *Agent) has(set string) held {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.held[set]
}

func (a *Agent) hasNow(set string, now held) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.held[set] == now {
		return
	}
	a.held[set] = now
	if err := keepsHeld(a.Folder, a.held); err != nil {
		a.Log.Warn(fmt.Sprintf("What this server has of the files (%s) cannot be written down: %s", set, err))
	}
}

// listed is what a server says of a set of files.
type listed struct {
	mirror.Listing
	Whole bool `json:"whole"`
}

// fileIs says beside a file what it is, as it was opened.
const fileIs = "Wata-File"

// lists is what this server, which leads, says of a set of its files, or why it does not and the status of that.
func (a *Agent) lists(name string) (l listed, status int, err error) {
	set, is := mirror.Of(name)
	if !is {
		return l, http.StatusNotFound, errors.New("There is no such set of files.")
	}
	has := a.has(set.Name)
	if has.From != a.settings.Name { // its copy of the former leader's is still ending
		return l, http.StatusConflict, errors.New("This server only begins to lead: its files are not the ones to copy yet.")
	}
	l.Whole = has.all()
	if l.Listing, err = set.List(a.Base); err != nil {
		return l, http.StatusInternalServerError, err
	}
	return l, http.StatusOK, nil
}

// sends answers those that copy this server's files.
func (a *Agent) sends(mux *http.ServeMux) {
	allowed := func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case !a.holdsData(link.From(r.Context()).Name):
			refuse(w, http.StatusForbidden, errors.New("This server holds nothing of WATA."))
		case !a.leading.Load():
			refuse(w, http.StatusConflict, errors.New("This server does not lead: its files are not the ones to copy."))
		default:
			return true
		}
		return false
	}
	mux.HandleFunc("POST /files", func(w http.ResponseWriter, r *http.Request) {
		var asked named
		if !allowed(w, r) || !read(w, r, &asked) {
			return
		}
		if l, status, err := a.lists(asked.Name); err != nil {
			refuse(w, status, err)
		} else {
			reply(w, l)
		}
	})
	mux.HandleFunc("POST /env", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		e, err := envOf(a.Base)
		if err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, e)
	})
	mux.HandleFunc("POST /file", func(w http.ResponseWriter, r *http.Request) {
		var asked file
		if !allowed(w, r) || !read(w, r, &asked) {
			return
		}
		from, is, err := mirror.Open(a.Base, asked.Path)
		if errors.Is(err, fs.ErrNotExist) {
			refuse(w, http.StatusGone, err)
			return
		} else if err != nil {
			refuse(w, http.StatusNotFound, err)
			return
		}
		defer from.Close()
		is.Path = "" // the one that asks knows it
		text, err := json.Marshal(is)
		if err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}
		w.Header().Set(fileIs, string(text))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(is.Size, 10))
		_, _ = io.CopyN(w, from, is.Size) // what is added meanwhile comes the next time
	})
}

// mirrors keeps one set of files as the leader has it, while this server follows one.
func (a *Agent) mirrors(ctx context.Context, set mirror.Set) {
	said := ""
	for {
		if from := a.following.Load(); a.leading.Load() {
			a.leadsWith(set.Name)
		} else if from != nil && *from != "" {
			if words, news := a.copied(ctx, set, *from); news && words != said && ctx.Err() == nil {
				if words != "" {
					a.Log.Warn(words)
				} else {
					a.Log.Info(fmt.Sprintf("The leader's files (%s) are all copied again.", set.Name))
				}
				said = words
			}
		}
		next := time.NewTimer(a.untilNext(set))
		select {
		case <-ctx.Done():
			next.Stop()
			return
		case <-a.hurried[set.Name]:
			next.Stop()
		case <-next.C:
		}
	}
}

// untilNext is how long a set waits to be copied again.
func (a *Agent) untilNext(set mirror.Set) time.Duration {
	every := set.Every
	if a.Timing.Lead < cluster.Usual.Lead {
		every = a.Timing.Lead / 4 // the tests'
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if no := (*refusal)(nil); errors.As(a.tried[set.Name].err, &no) && no.status == http.StatusConflict {
		return min(every, leadsSoon) // else it has none of that one's files for as long, and is not given the lead
	}
	return every
}

// leadsWith makes what this server has of a set its own, as it begins to lead. What it had last of a while ago may lack something,
// and nobody can say what: the others then keep what they have and it does not.
func (a *Agent) leadsWith(set string) {
	a.mu.Lock()
	had, last := a.held[set], a.files[set].At
	delete(a.files, set) // whoever leads next, what it had before is of the past
	if of, is := a.tried[set]; is {
		of.from, of.once, of.err = "", nil, nil
		a.tried[set] = of
	}
	a.mu.Unlock()
	if had.From == a.settings.Name {
		return
	}
	if time.Since(last) > cluster.FilesLast[set]+takeoverLasts {
		had = had.lacks(had.From)
	}
	a.hasNow(set, had.leads(a.settings.Name))
}

// copied makes a set of files what the leader has, and gives what is wrong with that, "" for nothing. There is no news of it while
// the lead moves.
func (a *Agent) copied(ctx context.Context, set mirror.Set, from string) (words string, news bool) {
	began := time.Now().UTC() // what changed since may not be in it
	a.mu.Lock()
	last := a.tried[set.Name]
	if last.from != from { // another one leads: nothing of what it has was copied yet
		last = tried{from: from}
		delete(a.files, set.Name)
	}
	a.mu.Unlock()
	err := fault.Try(func() (err error) { words, err = a.mirror(ctx, set, from, &last.once); return err })
	a.mu.Lock()
	defer a.mu.Unlock()
	last.at, last.err = began, err
	a.tried[set.Name] = last
	seen, no := a.files[set.Name], (*refusal)(nil)
	switch {
	case err == nil:
		seen.At, seen.Error, news = began, "", true
	case errors.Is(err, errNoMore):
		seen.Error = "" // nothing failed, and not all was copied
	default:
		seen.Error = err.Error()
		if !errors.As(err, &no) || no.status != http.StatusConflict { // that one does not lead yet
			words, news = fmt.Sprintf("The leader's files (%s) are not all copied: %s", set.Name, err), true
		}
	}
	a.files[set.Name] = seen
	return words, news
}

// hurry has a set of files copied again now.
func (a *Agent) hurry(name string) error {
	next, is := a.hurried[name]
	if !is {
		return errors.New("There is no such set of files.")
	}
	select {
	case next <- struct{}{}:
	default: // it is to be already
	}
	return nil
}

// hurryAll has them all looked at again now: this server leads, or follows another one.
func (a *Agent) hurryAll() {
	for _, set := range mirror.Sets {
		_ = a.hurry(set.Name)
	}
}

// copiesNow copies the leader's files once more, and comes back once each set was, from what there was as it was asked.
func (a *Agent) copiesNow(ctx context.Context) error {
	asked := time.Now()
	for _, set := range mirror.Sets {
		if err := a.hurry(set.Name); err != nil {
			return err
		}
	}
	for {
		var wrong error
		done := true
		a.mu.Lock()
		for _, set := range mirror.Sets {
			if last := a.tried[set.Name]; last.at.Before(asked) {
				done = false
			} else {
				wrong = errors.Join(wrong, last.err)
			}
		}
		a.mu.Unlock()
		if done {
			return wrong
		}
		if err := pause.For(ctx, 20*time.Millisecond); err != nil {
			return errors.New("The files were not all copied in time.")
		}
	}
}

// tried is how the last copy of a set went.
type tried struct {
	at   time.Time // when it began
	err  error
	from string
	once map[string]bool // what that one listed, while it has not all of the files (mirror.Copy)
}

// errNoMore is a copy that ended because this server follows that leader no more.
var errNoMore = errors.New("This server follows that one no more.")

func (a *Agent) mirror(ctx context.Context, set mirror.Set, from string, once *map[string]bool) (words string, err error) {
	m, is := a.named(from)
	if !is {
		return "", errNoMore
	}
	ctx, end := context.WithTimeoutCause(ctx, setWithin, fmt.Errorf("That took longer than %s, and goes on.", setWithin))
	defer end()
	had := a.has(set.Name)
	a.hasNow(set.Name, had.begins(from)) // before it is asked for them: it has written some that nobody has here
	var theirs listed
	asking, asked := context.WithTimeout(ctx, voteWithin)
	defer asked()
	if err := callOf(asking, a.client(m), "/files", named{set.Name}, &theirs, mostListed); err != nil {
		return "", err
	}
	// A server that begins to take the lead leaves its files as they are from there on.
	still := func() error {
		if now := a.following.Load(); now == nil || *now != from {
			return errNoMore
		}
		return context.Cause(ctx)
	}
	if err := still(); err != nil {
		return "", err
	}
	// Nor is it kept from its own by one that is still coming.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		defer stop()
		for still() == nil && pause.For(ctx, stepEvery) == nil {
		}
	}()
	how := mirror.Copy{Into: a.Base, Still: still, Fetch: func(ctx context.Context, name string) (mirror.File, io.ReadCloser, error) {
		return fetches(ctx, a.client(m), name)
	}}
	if theirs.Whole {
		*once = nil
	} else if how.Once = *once; how.Once == nil {
		how.Once = map[string]bool{}
	}
	if had.From != from {
		how.Aside = filepath.Join(a.Folder, asideFolder, fmt.Sprintf("%d-%s", a.known.Load().Term, from))
	}
	done, err := set.Take(ctx, theirs.Listing, how)
	if done.Aside > 0 {
		a.Log.Warn(fmt.Sprintf("%d files (%s) are not as this server had them, since %s leads: its own are kept in %s.", done.Aside, set.Name, from, how.Aside))
		a.keepsTwo()
	}
	if err != nil { // failed, or cut short: were it to lead now, the others would remove what did not come
		a.hasNow(set.Name, had.lacks(from))
	}
	if !theirs.Whole {
		*once = listedBy(theirs.Files, how.Once, err == nil)
	}
	if err == nil && set.Name == "settings" {
		err = a.takesEnv(ctx, m, still)
	}
	if why := still(); why != nil {
		return "", why
	}
	if err != nil {
		return "", err
	}
	a.hasNow(set.Name, had.ends(from, theirs.Whole))
	if len(theirs.Odd) > 0 {
		words = fmt.Sprintf("The leader's files (%s) are all copied but for what is no plain file there: %s", set.Name, strings.Join(theirs.Odd[:min(3, len(theirs.Odd))], ", "))
	}
	return words, nil
}

// listedBy is what a leader that may lack some of the files has listed until now. Once a copy ended, what it listed before and has
// removed since is removed here too, and is to be known no more.
func listedBy(files []mirror.File, before map[string]bool, ended bool) map[string]bool {
	now := map[string]bool{}
	if !ended {
		maps.Copy(now, before)
	}
	for _, one := range files {
		now[one.Path] = true
	}
	return now
}

// keepsTwo leaves the newest two of the folders where this server kept what it had of its own.
func (a *Agent) keepsTwo() {
	in := filepath.Join(a.Folder, asideFolder)
	all, err := os.ReadDir(in)
	term := func(one fs.DirEntry) int64 {
		number, _, _ := strings.Cut(one.Name(), "-")
		is, _ := strconv.ParseInt(number, 10, 64)
		return is
	}
	slices.SortStableFunc(all, func(x, y fs.DirEntry) int { return cmp.Compare(term(y), term(x)) })
	for _, old := range all[min(2, len(all)):] {
		err = errors.Join(err, os.RemoveAll(filepath.Join(in, old.Name())))
	}
	if err != nil {
		a.Log.Warn(fmt.Sprintf("What this server had of its own before cannot be removed: %s", err))
	}
}

// takesEnv keeps what the servers have in common of .env as the leader has it.
func (a *Agent) takesEnv(ctx context.Context, m cluster.Member, still func() error) error {
	ctx, end := context.WithTimeout(ctx, voteWithin)
	defer end()
	var theirs env
	if err := call(ctx, a.client(m), "/env", nil, &theirs); err != nil {
		return err
	}
	if err := still(); err != nil {
		return err
	}
	changed, err := theirs.takes(a.Base, a.settings.Address)
	if changed {
		a.Log.Info("What the servers share of .env was taken from " + m.Name + ".")
	}
	return err
}

// fetches asks for a file as the leader has it by now.
func fetches(ctx context.Context, client *http.Client, name string) (is mirror.File, _ io.ReadCloser, err error) {
	text, err := json.Marshal(file{name})
	if err != nil {
		return is, nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://wata/file", bytes.NewReader(text))
	if err != nil {
		return is, nil, err
	}
	answer, err := client.Do(r)
	if err != nil {
		return is, nil, err
	}
	switch {
	case answer.StatusCode == http.StatusGone:
		err = mirror.ErrGone
	case answer.StatusCode != http.StatusOK:
		err = refusedBy(answer.StatusCode, io.LimitReader(answer.Body, mostSaid))
	default:
		err = json.Unmarshal([]byte(answer.Header.Get(fileIs)), &is)
	}
	if err != nil {
		_ = answer.Body.Close()
		return is, nil, err
	}
	return is, answer.Body, nil
}
