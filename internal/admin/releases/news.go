package releases

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	lookEvery  = 5 * time.Second
	tellWithin = 10 * time.Second
	// tellAgain is how long what Telegram did not take waits before it is said again.
	tellAgain = time.Minute
	// mostRemembered is how many announcements of a kind are remembered.
	mostRemembered = 50
	// stillNews is how old an outcome may be for a console that has announced nothing yet: it has nothing to say of an old one.
	stillNews = time.Hour
)

// Keep follows the status until ctx ends: the open pages are told when it changes, and what is news is said once.
func (r *Releases) Keep(ctx context.Context) {
	for {
		if err := r.look(ctx); err != nil && ctx.Err() == nil {
			r.Log.Warn("Could not read the release's status: " + err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(lookEvery):
		}
	}
}

func (r *Releases) look(ctx context.Context) error {
	file, err := os.Stat(r.StatusFile)
	if err != nil {
		return nil //nolint:nilerr // watadeploy has said nothing yet
	}
	status := r.Status()
	if written := file.ModTime(); !written.Equal(r.seen) {
		r.seen = written
		r.Publish("release", pyjson.Obj("applying", r.Applying(status).Len() > 0, "last", status.In("last").Get("id")))
	}
	config, err := jsonfile.Object(r.ConfigPath)
	if err != nil {
		config = &pyjson.Object{} // its hours are then not known, and nothing is reminded
	}
	return r.announce(ctx, status, config)
}

// announce says on Telegram what is news in a status, each thing once. What Telegram did not take is news again a little later,
// with whatever has come since.
func (r *Releases) announce(ctx context.Context, status, config *pyjson.Object) error {
	if r.now().Before(r.again) {
		return nil
	}
	path := filepath.Join(r.Folder, "announced.json")
	announced := r.unwritten
	if announced == nil {
		var err error
		if announced, err = jsonfile.Object(path); err != nil {
			announced = nil // before the first
		}
	}
	found := r.news(status, config, announced)
	for _, one := range found.messages {
		if !r.tell(ctx, one.text) {
			one.forget()
			r.again = r.now().Add(tellAgain)
		}
	}
	now := found.object()
	if r.unwritten == nil && sameAs(now, announced) {
		return nil
	}
	if err := r.write(path, now); err != nil {
		r.unwritten = now // it was said: not again at each look
		return err
	}
	r.unwritten = nil
	return nil
}

func sameAs(now, announced *pyjson.Object) bool {
	for key, value := range now.All() {
		if !pyjson.Equal(value, announced.Get(key)) {
			return false
		}
	}
	return true
}

// tell says a message on Telegram, and whether it was taken.
func (r *Releases) tell(ctx context.Context, message string) bool {
	if r.Notify == nil {
		return true
	}
	telling, cancel := context.WithTimeout(ctx, tellWithin)
	defer cancel()
	err := r.Notify(telling, message)
	if err != nil && ctx.Err() == nil {
		_, why := logging.Words(err)
		r.Log.Warn("Could not say on Telegram what the deploy did, which is tried again: " + why)
	}
	return err == nil
}

// news is what there is to say, and what will be remembered once it is.
type news struct {
	messages                  []message
	applies, config, cleanups *said
	reminded                  any // the day on which what waits was last said
}

// message is one of them. When it was not taken, it is forgotten: it is then still to be said.
type message struct {
	text   string
	forget func()
}

func (n *news) say(text string, forget func()) {
	n.messages = append(n.messages, message{text, forget})
}

func (n *news) object() *pyjson.Object {
	return pyjson.Obj("applies", n.applies.newest(), "config", n.config.newest(), "cleanups", n.cleanups.newest(), "reminded_on", n.reminded)
}

// news is what is to be said of a status, by what was announced before.
func (r *Releases) news(status, config, announced *pyjson.Object) *news {
	recent := func(record *pyjson.Object) bool {
		return announced.Len() > 0 || record.Text("finished_at") >= r.ago(stillNews)
	}
	n := &news{
		applies: remembered(announced, "applies"), config: remembered(announced, "config"), cleanups: remembered(announced, "cleanups"),
		reminded: announced.Get("reminded_on"),
	}
	if last := status.In("last"); pyjson.Truthy(last.Get("done")) && n.applies.first(last.Get("id")) && recent(last) {
		n.say(outcome(last), n.applies.without(last.Get("id")))
	}
	if apply := status.In("applying"); !pyjson.Truthy(apply.Get("done")) && r.Applying(status) == nil && n.applies.first(apply.Get("id")) {
		// watadeploy's next command closes it under the same id: it is said once.
		n.say(fmt.Sprintf("⚠️ WATA: what %s was applying (%s) stopped without a word: watastatus on the server says what runs",
			asker(apply), pytext.Str(apply.Get("version"))), n.applies.without(apply.Get("id")))
	}
	if last := status.In("cleanup"); n.cleanups.first(last.Get("id")) && recent(last) {
		n.say(cleanup(last), n.cleanups.without(last.Get("id")))
	}
	for _, image := range status.In("config").Objects("images") {
		name, detail := pytext.Str(image.Get("image")), pytext.Str(image.Get("detail"))
		if image.Get("accepted") != false || !n.config.first(name+"|"+detail) {
			continue
		}
		users, next := "the newest release", "it is applied"
		if containers := texts(image.List("containers")); len(containers) > 0 {
			users, next = strings.Join(containers, ", "), "it restarts"
		}
		cure := "correct the file before " + next
		if newest := pytext.Str(status.Get("newest")); !strings.HasSuffix(name, ":"+newest) { // which is no cure for itself
			cure = "apply " + newest + " to it before it restarts"
		}
		n.say(fmt.Sprintf("⚠️ WATA: %s on %s would not start on config.json as it is (%s): %s", users, name, detail, cure),
			n.config.without(name+"|"+detail))
	}
	waiting := names(Waiting(status))
	day, err := deploy.ClosedDay(config, pytime.Timestamp(r.now()))
	if err != nil {
		day = "" // the hours are not known: nothing is reminded
	}
	if before := n.reminded; len(waiting) > 0 && day != "" && before != day {
		n.reminded = day
		n.say(fmt.Sprintf("🕗 WATA %s waits for %s: apply it from the System page, or with watadeploy apply on the server",
			pytext.Str(status.Get("newest")), strings.Join(waiting, ", ")), func() { n.reminded = before })
	}
	return n
}

// said are the names of what was announced already, of one kind, the oldest first.
type said struct{ names []any }

func remembered(announced *pyjson.Object, kind string) *said {
	return &said{slices.Clone(announced.List(kind))}
}

// first says whether something is announced for the first time, and remembers it. What has no name never is.
func (s *said) first(name any) bool {
	if !pyjson.Truthy(name) || slices.ContainsFunc(s.names, func(one any) bool { return pyjson.Equal(one, name) }) {
		return false
	}
	s.names = append(s.names, name)
	return true
}

// without gives what forgets a name again.
func (s *said) without(name any) func() {
	return func() { s.names = slices.DeleteFunc(s.names, func(one any) bool { return pyjson.Equal(one, name) }) }
}

func (s *said) newest() []any {
	return append([]any{}, s.names[max(0, len(s.names)-mostRemembered):]...)
}
