package liveprices

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// drained is what a queue holds, each run of one message said once with how long it is.
func drained(queue chan *pyjson.Object) []any {
	runs := []any{}
	for {
		select {
		case message := <-queue:
			if last := len(runs) - 1; last >= 0 {
				if run := runs[last].([]any); pyjson.Equal(run[0], message) {
					run[1] = run[1].(int) + 1
					continue
				}
			}
			runs = append(runs, []any{message, 1})
		default:
			return runs
		}
	}
}

func TestWhatEachChartHoldsIsWhatThePythonsWould(t *testing.T) {
	reference.Each(t, "watched", func(c struct {
		Ops  string `json:"ops"`
		Said string `json:"said"`
	}) error {
		live := New(nil, slog.New(slog.DiscardHandler))
		type watching struct {
			ref   string
			queue chan *pyjson.Object
		}
		var queues []watching
		read, err := pyjson.UnmarshalString(c.Ops)
		if err != nil {
			return err
		}
		said := []any{}
		for _, one := range read.([]any) {
			op := one.([]any)
			number := func(i int) int {
				whole, _ := pyjson.Whole(op[i])
				return int(whole)
			}
			switch op[0] {
			case "subscribe":
				queues = append(queues, watching{op[1].(string), live.Subscribe(op[1].(string))})
			case "unsubscribe":
				live.Unsubscribe(queues[number(1)].ref, queues[number(1)].queue)
			case "dispatch":
				live.Dispatch(op[1].(*pyjson.Object))
			case "flood":
				for range number(2) {
					live.Dispatch(op[1].(*pyjson.Object))
				}
			case "drain":
				said = append(said, drained(queues[number(1)].queue))
			case "snapshot":
				said = append(said, live.Snapshot(op[1].(string)))
			case "tell":
				live.mu.Lock()
				live.connected = op[1].(bool)
				live.lastError, _ = op[2].(string)
				live.tell(live.connected, op[2])
				live.mu.Unlock()
			}
		}
		got, err := pyjson.Marshal(said, pyjson.Style{})
		if err != nil {
			return err
		}
		if string(got) != c.Said {
			n := 0
			for n < len(got) && n < len(c.Said) && got[n] == c.Said[n] {
				n++
			}
			return fmt.Errorf("byte %d: got %.200s want %.200s", n, got[max(n-80, 0):], c.Said[max(n-80, 0):])
		}
		return nil
	})
}
