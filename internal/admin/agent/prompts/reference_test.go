package prompts

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestWhatTheAgentIsToldIsPythonsWords(t *testing.T) {
	type question struct {
		Calls, Backtests                                                                         int
		Usd, Spent                                                                               reference.Float
		Task, Notes, Last, Entries, Paused, Changes, Files, Experiment, Facts, Text string
		Want                                                                                     []string
	}
	reference.Each(t, "said", func(q question) error {
		read := func(text string) any {
			value, err := pyjson.UnmarshalString(text)
			if err != nil {
				t.Fatal(err)
			}
			return value
		}
		object := func(text string) *pyjson.Object {
			value, _ := read(text).(*pyjson.Object)
			return value
		}
		objects := func(text string) (out []*pyjson.Object) {
			for _, one := range read(text).([]any) {
				out = append(out, one.(*pyjson.Object))
			}
			return out
		}
		usd, spent := float64(q.Usd), float64(q.Spent)
		task, noted := object(q.Task), objects(q.Notes)
		got := []string{
			Limits(q.Calls, q.Backtests, usd), WrapUp(q.Text), MemoryIndex(objects(q.Entries), object(q.Paused)),
			MemoryChanges(objects(q.Changes)), Subject("run", "x", q.Text), Files(objects(q.Files)),
			TaskOpening(q.Text, usd, q.Backtests, "d"), TaskGoingOn(spent, usd, q.Calls, q.Backtests, "d"),
			ClaudeWork(noted, q.Calls, q.Backtests), ClaudeEnded(task, noted, true), ClaudeEnded(task, noted, false),
			Followed("t1", task, noted, q.Last), Skeptic(object(q.Experiment)),
			Triage(q.Text, object(q.Facts), q.Backtests),
		}
		for i := range got {
			if got[i] != q.Want[i] {
				at := 0
				for at < min(len(got[i]), len(q.Want[i])) && got[i][at] == q.Want[i][at] {
					at++
				}
				from := max(0, at-200)
				return reference.Different("words "+strings.Repeat("I", i), got[i][from:min(len(got[i]), at+200)],
					q.Want[i][from:min(len(q.Want[i]), at+200)])
			}
		}
		return nil
	})
}
