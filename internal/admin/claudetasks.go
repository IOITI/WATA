package admin

import (
	"context"

	"github.com/IOITI/wata/internal/admin/agent/conversations"
	"github.com/IOITI/wata/internal/admin/endpoint/tools"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/pyjson"
)

// claudesTasks are the AI agent's research tasks as Claude works them through the endpoint.
type claudesTasks struct {
	agent  *conversations.Agent
	teller *teller.Teller
	queue  *queue.Queue
}

func (t claudesTasks) Tasks(offset int) (*pyjson.Object, error) { return t.agent.ClaudeTasks(offset) }

func (t claudesTasks) Task(ctx context.Context, id, part string, offset int) (*pyjson.Object, error) {
	return t.agent.ClaudeTask(ctx, id, part, offset)
}

// New makes one, said on Telegram once it ends when asked, as a task of its page with "Tell me on Telegram".
func (t claudesTasks) New(ctx context.Context, asked tools.NewTask) (*pyjson.Object, error) {
	made, err := t.agent.NewClaudeTask(ctx, conversations.ClaudeNew{
		Goal: asked.Goal, Backtests: asked.Backtests, Hours: asked.Hours, Dollars: asked.Dollars, Via: asked.Via,
		Follows: asked.Follows,
	})
	if err != nil || !asked.Tell {
		return made, err
	}
	if _, err := t.teller.Add(teller.Note{Conversation: made.Text("id"), Kind: teller.Task}); err != nil {
		return nil, err
	}
	return made, nil
}

func (t claudesTasks) Note(id, text, via string) (*pyjson.Object, error) {
	return t.agent.ClaudeNote(id, text, via)
}

func (t claudesTasks) Take(id, via string) (*pyjson.Object, error) {
	return t.agent.ClaudeTake(id, via)
}

func (t claudesTasks) Room(id, _ string, backtests int) (*pyjson.Object, error) {
	return t.agent.ClaudeRoom(id, backtests)
}

func (t claudesTasks) Ran(id, run, tool, via string) (*pyjson.Object, error) {
	return t.agent.ClaudeRan(id, run, tool, via)
}

// Done ends one, and says which of its next hypotheses the research queue took: a full queue takes none.
func (t claudesTasks) Done(id string, ending tools.Ending) (*pyjson.Object, error) {
	ended, err := t.agent.ClaudeDone(id, conversations.Done{
		Conclusion: ending.Conclusion, NextSteps: ending.NextSteps, RunsKept: ending.RunsKept,
		NextHypotheses: ending.NextHypotheses, Via: ending.Via,
	})
	if err != nil {
		return nil, err
	}
	left := ended.In("conclusion").List("next_hypotheses")
	there := map[any]bool{}
	if len(left) > 0 {
		waiting, err := t.queue.Load(nil)
		if err != nil {
			return nil, err
		}
		for _, item := range waiting.Objects("items") {
			if item.Get("conversation_from") == id {
				there[item.Get("title")] = true
			}
		}
	}
	queued, refused := []any{}, []any{}
	for _, one := range left {
		hypothesis, _ := one.(*pyjson.Object)
		if title := hypothesis.Get("title"); there[title] {
			queued = append(queued, title)
		} else {
			refused = append(refused, title)
		}
	}
	answer := ended.Clone()
	answer.Set("queued", queued)
	answer.Set("not_queued", refused)
	return answer, nil
}
