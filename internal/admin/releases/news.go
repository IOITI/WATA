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
	config, err := r.config()
	if err != nil {
		return err
	}
	messages, err := r.news(status, config)
	if err != nil {
		return err
	}
	for _, message := range messages {
		r.tell(ctx, message)
	}
	return nil
}

func (r *Releases) tell(ctx context.Context, message string) {
	if r.Notify == nil {
		return
	}
	telling, cancel := context.WithTimeout(ctx, tellWithin)
	defer cancel()
	if err := r.Notify(telling, message); err != nil && ctx.Err() == nil {
		_, why := logging.Words(err)
		r.Log.Warn("Could not say on Telegram what the deploy did: " + why)
	}
}

// config is the configuration as it is on the disk, empty when it cannot be read.
func (r *Releases) config() (*pyjson.Object, error) {
	value, err := jsonfile.Read(r.ConfigPath)
	if err != nil {
		return &pyjson.Object{}, nil //nolint:nilerr // its hours are then not known, and nothing is reminded
	}
	config, is := value.(*pyjson.Object)
	if !is {
		return nil, deploy.NoObject(value)
	}
	return config, nil
}

// news is what is to be said now, once, by the status as it is. It is remembered as said.
func (r *Releases) news(status, config *pyjson.Object) ([]string, error) {
	path := filepath.Join(r.Folder, "announced.json")
	announced, err := jsonfile.Object(path)
	if err != nil {
		announced = nil
	}
	recent := func(record *pyjson.Object) bool {
		return announced.Len() > 0 || record.Text("finished_at") >= r.ago(stillNews)
	}
	var messages []string
	applies, refusals, cleanups := remembered(announced, "applies"), remembered(announced, "config"), remembered(announced, "cleanups")

	if last := status.In("last"); pyjson.Truthy(last.Get("done")) && applies.first(last.Get("id")) && recent(last) {
		messages = append(messages, outcome(last))
	}
	if apply := status.In("applying"); !pyjson.Truthy(apply.Get("done")) && r.Applying(status) == nil && applies.first(apply.Get("id")) {
		// watadeploy's next command closes it under the same id: it is said once.
		messages = append(messages, fmt.Sprintf(
			"⚠️ WATA: what %s was applying (%s) stopped without a word: watadeploy status on the server says what runs",
			asker(apply), pytext.Str(apply.Get("version"))))
	}
	if last := status.In("cleanup"); cleanups.first(last.Get("id")) && recent(last) {
		messages = append(messages, cleanup(last))
	}
	for _, image := range status.In("config").Objects("images") {
		name, detail := pytext.Str(image.Get("image")), pytext.Str(image.Get("detail"))
		if image.Get("accepted") != false || !refusals.first(name+"|"+detail) {
			continue
		}
		users := "the newest release"
		if containers := texts(image.List("containers")); len(containers) > 0 {
			users = strings.Join(containers, ", ")
		}
		messages = append(messages, fmt.Sprintf(
			"⚠️ WATA: %s on %s would not start on config.json as it is (%s): apply %s to it before it restarts",
			users, name, detail, pytext.Str(status.Get("newest"))))
	}
	reminded := announced.Get("reminded_on")
	waiting := names(Waiting(status))
	day, err := deploy.ClosedDay(config, pytime.Timestamp(r.now()))
	if err != nil {
		return nil, err
	}
	if len(waiting) > 0 && day != "" && reminded != day {
		messages = append(messages, fmt.Sprintf(
			"🕗 WATA %s waits for %s: apply it from the System page, or with watadeploy apply on the server",
			pytext.Str(status.Get("newest")), strings.Join(waiting, ", ")))
		reminded = day
	}
	now := pyjson.Obj("applies", applies.newest(), "config", refusals.newest(), "cleanups", cleanups.newest(), "reminded_on", reminded)
	for key, value := range now.All() {
		if !pyjson.Equal(value, announced.Get(key)) {
			return messages, r.write(path, now)
		}
	}
	return messages, nil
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

func (s *said) newest() []any {
	return append([]any{}, s.names[max(0, len(s.names)-mostRemembered):]...)
}
