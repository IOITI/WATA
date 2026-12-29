package proposals

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

const conversation = "20261012-080000-a1b2c3"

// memory is the conversations' store, held in memory: what is read is what was written, as from its files.
type memory struct {
	proposals           []byte
	activity, artefacts []*pyjson.Object
}

func (m *memory) Proposals(string) (*pyjson.Object, error) {
	if m.proposals == nil {
		return &pyjson.Object{}, nil
	}
	value, err := pyjson.Unmarshal(m.proposals)
	object, _ := value.(*pyjson.Object)
	return object, err
}

func (m *memory) WriteProposals(_ string, all *pyjson.Object) error {
	written, err := pyjson.Marshal(all, pyjson.Style{Unicode: true, Indent: 1})
	m.proposals = written
	return err
}

func (m *memory) AddArtefact(value *pyjson.Object) error {
	m.artefacts = append(m.artefacts, value)
	return nil
}

func (m *memory) Append(_, _ string, value *pyjson.Object) error {
	m.activity = append(m.activity, value)
	return nil
}

// fake is the backtests and the origins a story is given.
type fake struct {
	config  *pyjson.Object
	runs    *pyjson.Object
	carried []any
}

func (f *fake) LiveSettings() (settings.Settings, error) {
	if f.config == nil {
		return settings.Settings{}, refuse.NotPossiblef("The live configuration cannot be read: gone")
	}
	return settings.Live(f.config, nil), nil
}

func (f *fake) Get(run string) (*pyjson.Object, error) {
	if found := f.runs.In(run); found != nil {
		return found, nil
	}
	return nil, refuse.NotFoundf("No run '%s'", run)
}

func (f *fake) Carry(from, to string) error {
	f.carried = append(f.carried, []any{from, to})
	return nil
}

type story struct {
	p       *Proposals
	store   *memory
	fake    *fake
	scripts *pine.Scripts
	rules   *rulehistory.Store
	now     time.Time
	// The ids drawn, by the names the steps say them by, in the order they were made.
	names []struct{ name, real string }
}

func (s *story) name(kind, real string) {
	count := 0
	for _, one := range s.names {
		if one.real == real {
			return
		}
		if strings.HasPrefix(one.name, "$"+kind) {
			count++
		}
	}
	s.names = append(s.names, struct{ name, real string }{fmt.Sprintf("$%s%d", kind, count+1), real})
}

func (s *story) real(value any) any {
	switch value := value.(type) {
	case string:
		for _, one := range s.names {
			if one.name == value {
				return one.real
			}
		}
	case []any:
		list := make([]any, len(value))
		for i, one := range value {
			list[i] = s.real(one)
		}
		return list
	case *pyjson.Object:
		object := &pyjson.Object{}
		for key, one := range value.All() {
			object.Set(key, s.real(one))
		}
		return object
	}
	return value
}

func (s *story) named(text string) string {
	for _, one := range s.names {
		text = strings.ReplaceAll(text, one.real, one.name)
	}
	return text
}

func (s *story) revision() (string, error) {
	loaded, err := s.rules.Load()
	return loaded.Revision, err
}

func (s *story) step(do string, args *pyjson.Object) (any, error) {
	p, c := s.p, conversation
	id := args.Text("id")
	var by string
	by, _ = args.Get("by").(string)
	made := func(made *pyjson.Object, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		s.name("P", made.Text("id"))
		return made, nil
	}
	switch do {
	case "script":
		made, err := s.scripts.Create(pine.Draft{Name: args.Text("name"), Source: args.Text("source"),
			MadeBy: args.Text("made_by")})
		if err != nil {
			return nil, err
		}
		s.name("S", made.ID)
		return made.Version, nil
	case "save":
		script, err := s.scripts.Script(id)
		if err != nil {
			return nil, err
		}
		source := args.Text("source")
		saved, err := s.scripts.Save(id, script.Version, pine.Change{Source: &source})
		if err != nil {
			return nil, err
		}
		return saved.Version, nil
	case "rule":
		revision, err := s.revision()
		if err != nil {
			return nil, err
		}
		made, err := s.rules.Create(args.In("fields"), revision, pine.Mode(args.Text("mode")), args.Text("made_by"))
		if err != nil {
			return nil, err
		}
		s.name("R", made.Rule.ID)
		return args.Get("mode"), nil
	case "mode":
		revision, err := s.revision()
		if err != nil {
			return nil, err
		}
		saved, err := s.rules.SetMode(id, pine.Mode(args.Text("mode")), revision)
		if err != nil {
			return nil, err
		}
		return string(saved.Rule.Mode), nil
	case "wait":
		seconds, _ := pyjson.Whole(args.Get("seconds"))
		s.now = s.now.Add(time.Duration(seconds) * time.Second)
		return nil, nil
	case "carried":
		return s.fake.carried, nil
	case "config":
		all, _ := s.store.Proposals(c)
		return SettingsConfig(all.In(id), args.In("config"))
	case "testable":
		return Testable(args.Objects("changes")), nil
	case "script_change":
		return made(p.ForScript(c, 1, args))
	case "rule_change":
		return made(p.ForRule(c, 1, args))
	case "settings":
		return made(p.ForSettings(c, 1, args))
	case "new_script":
		return made(p.ForNewScript(c, 1, args))
	case "new_rule":
		return made(p.ForNewRule(c, 1, args))
	case "action":
		return made(p.ForAction(c, 2, args.In("arguments"), args.In("position")))
	case "apply", "dismiss", "into_editor":
		apply := func(conversation, id, by string) (*pyjson.Object, error) {
			return p.Apply(context.Background(), conversation, id, by)
		}
		settle := map[string]func(string, string, string) (*pyjson.Object, error){
			"apply": apply, "dismiss": p.Dismiss, "into_editor": p.IntoEditor}[do]
		settled, err := settle(c, id, by)
		if err != nil {
			return nil, err
		}
		for _, one := range [][2]string{{"S", "script_id"}, {"R", "rule_id"}} {
			if made := settled.In("result").Text(one[1]); made != "" {
				s.name(one[0], made)
			}
		}
		return settled, nil
	case "pending_settings":
		return p.PendingSettings(c, id)
	case "pending_action":
		return p.pendingAction(c, id, args.Text("kind"))
	case "settings_saved":
		return p.SettingsSaved(c, id, by, args.In("saved"))
	case "action_applied":
		if err := p.SettleAction(&proposed.Action{Conversation: c, ID: id}, by, args.Get("result")); err != nil {
			return nil, err
		}
		all, err := s.store.Proposals(c)
		return all.In(id), err
	}
	return nil, fmt.Errorf("no step %s", do)
}

func kind(err error) string {
	var no *Refused
	switch {
	case errors.As(err, &no):
		return "Refused"
	case refuse.Is(err, refuse.Invalid), errors.Is(err, pine.ErrInvalid):
		return "Invalid"
	case refuse.Is(err, refuse.NotPossible), errors.Is(err, pine.ErrConflict):
		return "NotPossible"
	case refuse.Is(err, refuse.NotFound), errors.Is(err, pine.ErrNotFound):
		return "NotFound"
	}
	return "unforeseen"
}

func read(text string) (any, error) { return pyjson.UnmarshalString(text) }

func written(value any) (string, error) {
	text, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	return string(text), err
}

type storyCase struct {
	Config    string `json:"config"`
	Backtests bool   `json:"backtests"`
	Runs      string `json:"runs"`
	Steps     []struct {
		Do   string `json:"do"`
		Args string `json:"args"`
	} `json:"steps"`
	Want []string `json:"want"`
	Kept string   `json:"kept"`
}

func TestProposalsAsPythonMakesThem(t *testing.T) {
	reference.Each(t, "stories", func(c storyCase) error {
		folder := t.TempDir()
		scripts := pine.NewScripts(filepath.Join(folder, "ta"))
		rules := &rulehistory.Store{Rules: pine.NewRules(scripts),
			History: rulehistory.New(scripts.Folder(), slog.New(slog.NewTextHandler(io.Discard, nil)))}
		config, err := read(c.Config)
		if err != nil {
			return err
		}
		runs, err := read(c.Runs)
		if err != nil {
			return err
		}
		f := &fake{}
		f.config, _ = config.(*pyjson.Object)
		f.runs, _ = runs.(*pyjson.Object)
		s := &story{store: &memory{}, fake: f, scripts: scripts, rules: rules,
			now: time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)}
		s.p = &Proposals{Store: s.store, Scripts: scripts, Rules: rules, Origins: f,
			Now: func() time.Time { return s.now }}
		if c.Backtests {
			s.p.Backtests = f
		}
		for i, step := range c.Steps {
			given, err := read(step.Args)
			if err != nil {
				return err
			}
			args, _ := s.real(given).(*pyjson.Object)
			value, err := s.step(step.Do, args)
			var outcome *pyjson.Object
			if err != nil {
				outcome = pyjson.Obj("error", kind(err)+": "+err.Error())
			} else {
				outcome = pyjson.Obj("ok", value)
			}
			got, err := written(outcome)
			if err != nil {
				return err
			}
			if got = s.named(got); got != c.Want[i] {
				return fmt.Errorf("step %d, %s %s\n got %s\nwant %s", i, step.Do, step.Args, got, c.Want[i])
			}
		}
		all, _ := s.store.Proposals(conversation)
		got, err := written([]any{all, s.store.activity, s.store.artefacts})
		if got = s.named(got); err == nil && got != c.Kept {
			return fmt.Errorf("kept\n got %.3000s\nwant %.3000s", got, c.Kept)
		}
		return err
	})
}
