package transcript

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func dumped(value any) string {
	return string(pyjson.MustMarshal(value, pyjson.Style{Compact: true, Unicode: true}))
}

func read(t *testing.T, text string) any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func obj(t *testing.T, text string) *pyjson.Object {
	value, _ := read(t, text).(*pyjson.Object)
	return value
}

func objects(t *testing.T, text string) []*pyjson.Object {
	return Blocks(read(t, text))
}

func same(what, got, want string) error {
	if got == want {
		return nil
	}
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	from := max(0, i-100)
	return fmt.Errorf("%s differs at %d\nGO %q\nPY %q", what, i, got[from:min(len(got), i+200)], want[from:min(len(want), i+200)])
}

func TestAConversationIsShownToThePagesAsPythonShowsIt(t *testing.T) {
	type question struct{ Meta, Activity, Proposals, Pending, Want, Shown string }
	reference.Each(t, "project", func(q question) error {
		lines := objects(t, q.Activity)
		got := dumped(Project(obj(t, q.Meta), lines, obj(t, q.Proposals), read(t, q.Pending)))
		return same("project", got, q.Want)
	})
}

func TestTheContextWindowIsViewedAsPythonViewsIt(t *testing.T) {
	type question struct {
		Lines, Messages, Composition, Made, Ending, Last, Size, Usage, Counted, Base, View, Model string
		WithoutFiles                                                                              string `json:"without_files"`
		WithoutThinking                                                                           string `json:"without_thinking"`
		Writers                                                                                   []string
		Written                                                                                   int64
	}
	reference.Each(t, "view", func(q question) error {
		lines := objects(t, q.Lines)
		messages, _ := read(t, q.Messages).([]any)
		reads := []string{"claude-opus-5-5"}
		var model any
		if q.Model != "" {
			model = q.Model
		}
		last := LastCall(lines)
		var said any
		if last != nil {
			said = last
		}
		view := ContextView(View{Model: "m", Label: "M", Window: 200_000, AnswerRoom: 64000, Tools: 3,
			Counted: obj(t, q.Counted), Base: obj(t, q.Base), Composition: obj(t, q.Composition), Last: last,
			ThinkingWritten: ThinkingWritten(lines, reads), Unread: []string{"a"}, Clearing: pyjson.Obj("at", 1),
			Files: 2})
		writers := ThinkingWriters(lines)
		block := pyjson.Obj("type", "text", "text", "é")
		for _, one := range []struct {
			what      string
			got, want string
		}{
			{"without files", dumped(WithoutFiles(messages)), q.WithoutFiles},
			{"without thinking", dumped(WithoutThinking(messages)), q.WithoutThinking},
			{"ending", dumped(EndingWithOperator(messages, block)), q.Ending},
			{"composition", dumped(Composition(messages)), q.Made},
			{"writers", dumped(append([]string{}, writers...)), dumped(append([]string{}, q.Writers...))},
			{"written", dumped(ThinkingWritten(lines, reads)), dumped(q.Written)},
			{"last", dumped(said), q.Last},
			{"size", dumped(CallSize(obj(t, q.Usage), model, "2026-12-24T09:00:00Z")), q.Size},
			{"view", dumped(view), q.View},
		} {
			if err := same(one.what, one.got, one.want); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestAConversationIsSentToTheAPIAsPythonSendsIt(t *testing.T) {
	type question struct {
		Lines, Want, Without string
		Files                int
	}
	held := map[string]string{"f1": "contenu é\u2028", "f2": "xxxxxxx"}
	files := func(id string) ([]byte, bool, error) {
		data, there := held[id]
		return []byte(data), there, nil
	}
	reference.Each(t, "sent", func(q question) error {
		lines := objects(t, q.Lines)
		for _, one := range []struct {
			files Files
			want  string
		}{{files, q.Want}, {nil, q.Without}} {
			got, err := APIMessages(lines, one.files)
			if err != nil {
				return err
			}
			if err := same("sent", dumped(got), one.want); err != nil {
				return err
			}
		}
		if got := FilesIn(lines); got != q.Files {
			return reference.Different("files of "+q.Lines, got, q.Files)
		}
		return nil
	})
}

func TestAnEmptyConversationUnderWayIsShown(t *testing.T) {
	shown := Project(pyjson.Obj("id", "c", "status", "running"), nil, &pyjson.Object{}, nil)
	if said, _ := shown.Get("requests").([]any); len(said) != 0 {
		t.Fatal(said)
	}
}
