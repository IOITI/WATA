package stream

import (
	"encoding/hex"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestFramesAreReadAsPythonReadsThem(t *testing.T) {
	type said struct {
		ID        string `json:"id"`
		Reference string `json:"reference"`
		Raw       bool   `json:"raw"`
		Payload   string `json:"payload"`
	}
	type question struct {
		Frame    string `json:"frame"`
		Messages []said `json:"messages"`
		Error    string `json:"error"`
	}
	reference.Each(t, "frames", func(q question) error {
		frame, err := hex.DecodeString(q.Frame)
		if err != nil {
			return err
		}
		got, ended := []said{}, ""
		for message, err := range Messages(frame) {
			if err != nil {
				ended = err.Error()
				break
			}
			one := said{ID: strconv.FormatUint(message.ID, 10), Reference: message.Reference}
			if raw, is := message.Payload.([]byte); is {
				one.Raw, one.Payload = true, hex.EncodeToString(raw)
			} else {
				one.Payload = string(pyjson.MustMarshal(message.Payload, pyjson.Style{}))
			}
			got = append(got, one)
		}
		if !slices.Equal(got, q.Messages) || ended != q.Error {
			return reference.Different(q.Frame, []any{got, ended}, []any{q.Messages, q.Error})
		}
		return nil
	})
}

func TestAReaderOfMessagesMayStop(t *testing.T) {
	frame := []byte("\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01a\x00\x02\x00\x00\x00{}")
	n := 0
	for message, err := range Messages(slices.Concat(frame, frame, frame)) {
		if err != nil || message.ID != 1 || message.Reference != "a" {
			t.Fatal(message, err)
		}
		if n++; n == 2 {
			break
		}
	}
	if n != 2 {
		t.Errorf("%d messages read", n)
	}
}

func TestAChangeIsMergedAsPythonMergesIt(t *testing.T) {
	type question struct {
		Told   string `json:"told"`
		Change string `json:"change"`
		Want   string `json:"want"`
	}
	written := func(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }
	object := func(text string) *pyjson.Object {
		value, err := pyjson.UnmarshalString(text)
		if err != nil {
			t.Fatal(err)
		}
		return value.(*pyjson.Object)
	}
	reference.Each(t, "merges", func(q question) error {
		told, change := object(q.Told), object(q.Change)
		if got := written(Merged(told, change)); got != q.Want {
			return reference.Different(q.Told+" and "+q.Change, got, q.Want)
		}
		if written(told) != q.Told || written(change) != q.Change {
			return reference.Different("what was merged is changed", written(told)+written(change), q.Told+q.Change)
		}
		return nil
	})
}
