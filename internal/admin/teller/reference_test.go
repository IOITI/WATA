package teller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// activityPage are the words that sent to a page by a name that it does not have.
var activityPage = []reference.Renamed{
	{Was: `The whole of it: AI agent \u203a Activity.`, Is: "The whole of it: the AI agent page."},
	{Was: ` AI agent \u203a Activity.`, Is: " See the AI agent page."},
}

func object(raw json.RawMessage) *pyjson.Object {
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		panic(err)
	}
	found, _ := value.(*pyjson.Object)
	return found
}

func TestWhatIsSaidOfAnAnswerIsPythons(t *testing.T) {
	reference.Each(t, "said", func(c struct{ Text, Want string }) error {
		if got := SaidOf(c.Text); got != c.Want {
			return reference.Different(fmt.Sprintf("%q", c.Text), got, c.Want)
		}
		return nil
	})
}

func TestTheMessagesArePythons(t *testing.T) {
	reference.Each(t, "messages", func(c struct {
		Note, Conversation json.RawMessage
		Want               *string
	}) error {
		got, ready := message(object(c.Note), object(c.Conversation))
		want := ""
		if c.Want != nil {
			want = *c.Want
		}
		if got != want || ready != (c.Want != nil) {
			return reference.Different(string(c.Note)+" "+string(c.Conversation), got, c.Want)
		}
		return nil
	}, activityPage...)
}

type agent struct {
	conversations *pyjson.Object
	questions     []*pyjson.Object
}

func (a *agent) Conversation(_ context.Context, id string) (*pyjson.Object, error) {
	if found := a.conversations.In(id); found != nil {
		return found, nil
	}
	return nil, refuse.NotFoundf("No conversation %s", id)
}

func (a *agent) WaitingQuestions(context.Context) ([]*pyjson.Object, error) { return a.questions, nil }

type warned struct{ lines *[][2]string }

func (w warned) Write(line []byte) (int, error) {
	var record struct{ Level, Msg string }
	if err := json.Unmarshal(line, &record); err != nil {
		return 0, err
	}
	level := map[string]string{"INFO": "INFO", "WARN": "WARNING", "ERROR": "ERROR"}[record.Level]
	*w.lines = append(*w.lines, [2]string{level, record.Msg})
	return len(line), nil
}

func TestTheTellersLivesArePythons(t *testing.T) {
	reference.Each(t, "lives", func(c struct {
		Steps []struct {
			At  float64 `json:"at"`
			Add *struct {
				Kind                string
				Conversation, Label *string
				Request             *int
				Text                *string
			} `json:"add"`
			Gave, Refused string
			Wrong         []*string `json:"wrong"`
			Tell          *struct {
				Conversations json.RawMessage
				Questions     []json.RawMessage
				Fails         []bool
				Sent          []string
			} `json:"tell"`
			Warned [][2]string       `json:"warned"`
			Files  map[string]string `json:"files"`
		} `json:"steps"`
		Files map[string]string `json:"files"`
	}) error {
		folder := t.TempDir()
		var at float64
		var lines [][2]string
		var sent []string
		var fails []bool
		made := &agent{}
		secrets := &logging.Secrets{}
		notify := func(_ context.Context, message string) error {
			if len(fails) > 0 {
				failing := fails[0]
				fails = fails[1:]
				if failing {
					return errors.New("Telegram did not answer")
				}
			}
			sent = append(sent, message)
			return nil
		}
		teller := New(folder, notify, func() time.Time { return time.UnixMicro(int64(at * 1e6)) }, secrets.Redact,
			slog.New(slog.NewJSONHandler(warned{&lines}, nil)))
		teller.Read(made)
		teller.keep = 3 // as the reference plays it
		ids := 0
		teller.id = func() string { ids++; return fmt.Sprintf("%08x", ids) }
		filesOf := func(whole bool) map[string]string {
			content, err := os.ReadFile(teller.path)
			if err != nil {
				return map[string]string{}
			}
			if !whole {
				sum := sha256.Sum256(content)
				content = []byte(hex.EncodeToString(sum[:])[:16])
			}
			return map[string]string{file: string(content)}
		}
		text := func(value *string) string {
			if value == nil {
				return ""
			}
			return *value
		}
		for i, step := range c.Steps {
			at, lines, sent = step.At, [][2]string{}, []string{}
			what := fmt.Sprintf("step %d", i)
			if add := step.Add; add != nil {
				kept, err := teller.Add(Note{Conversation: text(add.Conversation), Kind: add.Kind, Request: add.Request,
					Label: text(add.Label), Text: text(add.Text)})
				switch {
				case step.Refused != "":
					if err == nil || err.Error() != step.Refused {
						return reference.Different(what, err, step.Refused)
					}
				case err != nil:
					return err
				case kept.Text("id") != step.Gave:
					return reference.Different(what, kept.Text("id"), step.Gave)
				}
				if wrong := step.Wrong; wrong != nil {
					_, err := teller.Add(Note{Conversation: text(wrong[0]), Kind: text(wrong[1])})
					if err == nil || err.Error() != text(wrong[2]) {
						return reference.Different(what+" wrong", err, text(wrong[2]))
					}
				}
			} else {
				made.conversations, made.questions = object(step.Tell.Conversations), nil
				for _, question := range step.Tell.Questions {
					made.questions = append(made.questions, object(question))
				}
				fails = step.Tell.Fails
				if _, err := teller.TellDue(t.Context()); err != nil {
					return err
				}
				if fmt.Sprintf("%q", sent) != fmt.Sprintf("%q", step.Tell.Sent) {
					return reference.Different(what+" sent", fmt.Sprintf("%q", sent), fmt.Sprintf("%q", step.Tell.Sent))
				}
			}
			if fmt.Sprint(lines) != fmt.Sprint(step.Warned) {
				return reference.Different(what+" warned", lines, step.Warned)
			}
			if files := filesOf(false); fmt.Sprint(files) != fmt.Sprint(step.Files) {
				return reference.Different(what+" files", files, step.Files)
			}
		}
		if files := filesOf(true); fmt.Sprint(files) != fmt.Sprint(c.Files) {
			return reference.Different("the file at the end", files, c.Files)
		}
		return nil
	}, activityPage...)
}
