package notifier

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/telegram"
)

// lines keeps what is logged: each line after its level.
type lines []string

func (l *lines) Enabled(context.Context, slog.Level) bool { return true }
func (l *lines) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *lines) WithGroup(string) slog.Handler            { return l }
func (l *lines) Handle(_ context.Context, r slog.Record) error {
	*l = append(*l, r.Level.String()+" "+r.Message)
	return nil
}

func TestEachMessageOfTheQueueIsHandledAsPythonDoes(t *testing.T) {
	type question struct {
		Item    string // a character a byte
		Status  int
		Answer  string
		Failure string
		Posted  []string
		Lines   [][2]string
		Noted   [][2]any
		Waited  []reference.Float
		Kept    bool
	}
	reference.Each(t, "handled", func(q question) (different error) {
		var item []byte
		for _, character := range q.Item {
			item = append(item, byte(character))
		}
		var posted, noted []string
		var said lines
		sending := sender{
			log:  slog.New(&said),
			note: func(ok bool, detail string) { noted = append(noted, fmt.Sprint(ok, detail)) },
			write: func(_ context.Context, text any, within time.Duration) (telegram.Answer, error) {
				if within != 10*time.Second {
					different = reference.Different("how long a message may take", within, 10*time.Second)
				}
				posted = append(posted, string(pyjson.MustMarshal(pyjson.Obj("chat_id", 4242, "text", text), pyjson.Style{})))
				if q.Failure != "" {
					return telegram.Answer{}, &telegram.Unreachable{Requests: q.Failure}
				}
				answer := telegram.Answer{Status: q.Status}
				if body, err := pyjson.UnmarshalString(q.Answer); err == nil {
					answer.Body, _ = body.(*pyjson.Object)
				}
				return answer, nil
			},
		}
		var waited []reference.Float
		var kept bool
		synctest.Test(t, func(t *testing.T) {
			began := time.Now()
			kept = sending.handle(t.Context(), item) != nil
			if took := time.Since(began); took > 0 {
				waited = append(waited, reference.Float(took.Seconds()))
			}
		})
		var wantLines, wantNoted []string
		for _, line := range q.Lines {
			wantLines = append(wantLines, line[0]+" "+line[1])
		}
		for _, note := range q.Noted {
			wantNoted = append(wantNoted, fmt.Sprint(note[0], note[1]))
		}
		for _, one := range []struct {
			what      string
			got, want []string
		}{
			{"what is sent", posted, q.Posted}, {"what is said", said, wantLines}, {"what is noted", noted, wantNoted},
			{"what becomes of it", []string{fmt.Sprint(kept, waited)}, []string{fmt.Sprint(q.Kept, q.Waited)}},
		} {
			if !slices.Equal(one.got, one.want) {
				return reference.Different(fmt.Sprintf("%q: %s", item, one.what), one.got, one.want)
			}
		}
		return different
	})
}

// Python's library follows a redirection, and takes for sent a message that Telegram never saw. None is followed here.
func TestAMessageLedElsewhereIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var said lines
		sending := sender{
			log: slog.New(&said), note: func(bool, string) {},
			write: func(context.Context, any, time.Duration) (telegram.Answer, error) {
				return telegram.Answer{Status: 302}, nil
			},
		}
		if sending.handle(t.Context(), []byte(`{"message": "Position sold"}`)) == nil {
			t.Error("the message is lost")
		}
		if want := (lines{"ERROR Telegram refused a message (302): "}); !slices.Equal(said, want) {
			t.Errorf("said %q", said)
		}
	})
}

// Docker's stop, at each moment of a message.
func TestAStopLeavesTheMessageInTheQueueUnlessItIsSent(t *testing.T) {
	const stopAfter = 3 * time.Second
	taken := telegram.Answer{Status: 200}
	for name, one := range map[string]struct {
		answered time.Duration // how long after it was asked
		answer   telegram.Answer
		early    bool          // stopped before the message came
		left     time.Duration // when it is done with the message
		kept     bool
		said     lines
	}{
		"before it came":           {early: true, kept: true},
		"as it is sent":            {answered: 9 * time.Second, answer: taken, left: 9 * time.Second, said: lines{"INFO Sent to Telegram: Position sold"}},
		"as Telegram hangs":        {answered: time.Hour, left: 10 * time.Second, kept: true},
		"as it waits to try again": {answer: telegram.Answer{Status: 502}, left: 3 * time.Second, kept: true, said: lines{"ERROR Telegram refused a message (502): "}},
		"as Telegram fails, stopped": {
			answered: 4 * time.Second, answer: telegram.Answer{Status: 502}, left: 4 * time.Second, kept: true,
			said: lines{"ERROR Telegram refused a message (502): "},
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			var said lines
			asked := 0
			ctx, stop := context.WithTimeout(t.Context(), stopAfter)
			defer stop()
			if one.early {
				stop()
			}
			sending := sender{
				log: slog.New(&said), note: func(bool, string) {},
				write: func(ctx context.Context, _ any, _ time.Duration) (telegram.Answer, error) {
					asked++
					select {
					case <-ctx.Done():
						return telegram.Answer{}, ctx.Err()
					case <-time.After(one.answered):
						return one.answer, nil
					}
				},
			}
			began := time.Now()
			err := sending.handle(ctx, []byte(`{"message": "Position sold"}`))
			if took := time.Since(began); took != one.left {
				t.Errorf("%s: done after %s, not %s", name, took, one.left)
			}
			if (err != nil) != one.kept || !slices.Equal(said, one.said) || (asked == 0) != one.early {
				t.Errorf("%s: asked %d times, kept: %v, said %q", name, asked, err, said)
			}
		})
	}
}

func TestADocumentTooDeepIsDropped(t *testing.T) {
	item := slices.Concat([]byte(`{"message": `), slices.Repeat([]byte("["), 200_000), slices.Repeat([]byte("]"), 200_000), []byte("}"))
	if _, err := messageOf(item); err == nil || err.Error() != "RecursionError" {
		t.Errorf("%v", err)
	}
	if _, err := messageOf([]byte(`{"message": null}`)); errors.Is(err, nil) != true {
		t.Errorf("a message that is nothing: %v", err)
	}
}

func TestAServiceWithoutABotSaysSoNowAndThen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var said lines
		ctx, stop := context.WithTimeout(t.Context(), 25*time.Minute)
		defer stop()
		began := time.Now()
		withoutABot(ctx, slog.New(&said))
		if took := time.Since(began); took != 25*time.Minute || len(said) != 3 {
			t.Errorf("said %d times in %s: %q", len(said), took, said)
		}
	})
}
