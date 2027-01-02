package conversations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func objects(t *testing.T, text string) []*pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return pyjson.Obj("list", value).Objects("list")
}

func TestWhatAConversationIsAbout(t *testing.T) {
	whole, bare := (&world{}).agent(t, t.TempDir()), (&world{}).agent(t, t.TempDir())
	bare.Backtests, bare.Position, bare.Journal, bare.LuxAlgo = nil, nil, nil, nil
	reference.Each(t, "subjects", func(c struct {
		Given, Held, Found, Refused, Words string
		Bare                               bool
	}) error {
		agent := whole
		if c.Bare {
			agent = bare
		}
		var found any
		var err error
		if strings.HasPrefix(c.Given, "[") {
			var all []*pyjson.Object
			if all, err = agent.attached(context.Background(), objects(t, c.Given), objects(t, c.Held)); err == nil {
				found = anys(all)
			}
		} else {
			var one *pyjson.Object
			if one, err = agent.subject(context.Background(), object(c.Given)); one != nil {
				found = one
			}
		}
		if err != nil {
			kinds := map[refuse.Kind]string{refuse.Invalid: "InvalidRequest", refuse.NotPossible: "NotPossible",
				refuse.NotFound: "ScriptNotFound UnknownRun"}
			var refusal *refuse.Error
			if !errors.As(err, &refusal) || c.Refused == "" || !strings.Contains(kinds[refusal.Kind], c.Refused) || err.Error() != c.Words {
				return fmt.Errorf("%.300s: refused %q, wanted %s %q %s", c.Given, err.Error(), c.Refused, c.Words, c.Found)
			}
			return nil
		}
		if got := dumped(found, spacedStyle); got != c.Found {
			return fmt.Errorf("%.300s: got %s, wanted %s %q %s", c.Given, got, c.Refused, c.Words, c.Found)
		}
		return nil
	})
}

// told is a session that answers as Python's was, call after call.
type told struct {
	offered []string
	calls   []*toldCall
	wrong   error
}

type toldCall struct {
	Tool, Arguments, Text string
	Request               int
	IsError               bool `json:"is_error"`
	Picture               *string
}

func (*told) Close() error              { return nil }
func (s *told) Offers(name string) bool { return slices.Contains(s.offered, name) }

func (s *told) Call(_ context.Context, name string, arguments any, request int, _ func(string), _ func() bool) (*loop.Answer, error) {
	asked := strings.ReplaceAll(dumped(arguments, spacedStyle), escaped(manyLines()), "<lines>")
	if len(s.calls) == 0 || s.calls[0].Tool != name || s.calls[0].Arguments != asked || s.calls[0].Request != request {
		s.wrong = errors.Join(s.wrong, fmt.Errorf("called %s %s, %d", name, asked, request))
		return &loop.Answer{}, nil
	}
	one := s.calls[0]
	s.calls = s.calls[1:]
	answer := &loop.Answer{Text: one.Text, IsError: one.IsError}
	if one.Picture != nil {
		answer.Picture, answer.PictureTitle = []byte(*one.Picture), "Its day é"
	}
	return answer, nil
}

// manyLines is a draft too long to be shared whole.
func manyLines() string {
	var all strings.Builder
	for number := range 4000 {
		all.WriteString("line " + strconv.Itoa(number) + "\n")
	}
	return all.String()
}

func escaped(text string) string {
	quoted := dumped(text, spacedStyle)
	return quoted[1 : len(quoted)-1]
}

// onPaper are the days on paper of a case.
type onPaper struct {
	fakeBacktests
	days *pyjson.Object
}

func (p onPaper) Paper(bool) *pyjson.Object { return p.days }

func TestWhatIsSharedOfASubject(t *testing.T) {
	reference.Each(t, "shared", func(c struct {
		Subject, Text     string
		Offered, Pictures []string
		Paper             *string
		Files             map[string]string
		Calls             []*toldCall
	}) error {
		root := t.TempDir()
		for name, content := range c.Files {
			path := filepath.Join(root, name)
			if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(strings.ReplaceAll(content, "<lines>", manyLines())), 0o600)); err != nil {
				return err
			}
		}
		agent := (&world{}).agent(t, root)
		agent.Backtests = nil
		if c.Paper != nil {
			agent.Backtests = onPaper{days: object(*c.Paper)}
		}
		session := &told{offered: c.Offered, calls: c.Calls}
		text, pictures, err := agent.shared(reader{context.Background(), session, 2}, "20261201-101010-abcdef", object(c.Subject))
		if err = errors.Join(err, session.wrong); err != nil {
			return fmt.Errorf("%s: %w", c.Subject, err)
		}
		if len(session.calls) > 0 {
			return fmt.Errorf("%s: %d calls left", c.Subject, len(session.calls))
		}
		text = reference.Spaced(text)
		if count := utf8.RuneCountInString(text); count > 6000 {
			sum := sha256.Sum256([]byte(text))
			text = hex.EncodeToString(sum[:]) + " of " + strconv.Itoa(count)
		}
		if text != c.Text {
			at := 0
			for at < min(len(text), len(c.Text)) && text[at] == c.Text[at] {
				at++
			}
			from := max(0, at-60)
			return fmt.Errorf("%s, from character %d:\n  Go:     %.300q\n  Python: %.300q", c.Subject, at, text[from:], c.Text[from:])
		}
		shown := []string{}
		for _, one := range pictures {
			shown = append(shown, fmt.Sprintf("%s, %v, %s", one.PNG, one.Title, one.Tool))
		}
		if !slices.Equal(shown, c.Pictures) {
			return fmt.Errorf("%s: the pictures %q, wanted %q", c.Subject, shown, c.Pictures)
		}
		return nil
	})
}
