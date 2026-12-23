package stream

import (
	"encoding/binary"
	"errors"
	"fmt"
	"iter"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Message is one thing Saxo says on a stream.
type Message struct {
	ID uint64 // its number: a stream that comes back says the last it read, and is told what followed
	// Reference is that of the subscription it is about, given when it was asked for. One that begins with _ is about the
	// stream itself.
	Reference string
	Payload   any // read from its JSON, as package pyjson reads it; the bytes themselves when Saxo says it is none
}

// Messages are those a frame of the stream holds, in order. One that cannot be read ends them, with why: what followed it
// in the frame is lost with it.
//
// Each is its number (8 bytes, the lowest first), 2 bytes Saxo keeps for later, the length of its reference (1) and this
// reference, how its content is written (1: 0 for JSON), the length of its content (4) and this content.
func Messages(frame []byte) iter.Seq2[Message, error] {
	return func(yield func(Message, error) bool) {
		for rest := unread(frame); len(rest) > 0; {
			message, err := rest.message()
			if err != nil {
				yield(Message{}, err)
				return
			}
			if !yield(message, nil) {
				return
			}
		}
	}
}

// unread is what is left of a frame.
type unread []byte

func (u *unread) message() (Message, error) {
	id, err := u.take(8)
	if err != nil {
		return Message{}, err
	}
	*u = (*u)[min(2, len(*u)):]
	reference, err := u.takeCounted(1)
	if err != nil {
		return Message{}, err
	}
	format, err := u.take(1)
	if err != nil {
		return Message{}, err
	}
	content, err := u.takeCounted(4)
	if err != nil {
		return Message{}, err
	}
	m := Message{ID: binary.LittleEndian.Uint64(id), Payload: content}
	if m.Reference, err = pytext.DecodeStrict(reference); err != nil || format[0] != 0 {
		return m, err
	}
	text, err := pytext.DecodeStrict(content)
	if err != nil {
		return m, err
	}
	m.Payload, err = pyjson.UnmarshalString(text)
	return m, err
}

// take takes the next n bytes. Its error is the one Python gives for a frame cut short.
func (u *unread) take(n int) ([]byte, error) {
	if len(*u) < n {
		return nil, fmt.Errorf("unpack_from requires a buffer of at least %d bytes for unpacking %[1]d bytes at offset 0 (actual buffer size is %d)", n, len(*u))
	}
	taken := (*u)[:n]
	*u = (*u)[n:]
	return taken, nil
}

// takeCounted takes a length written on so many bytes, and as many bytes as it says.
func (u *unread) takeCounted(size int) ([]byte, error) {
	written, err := u.take(size)
	if err != nil {
		return nil, err
	}
	if size == 1 {
		return u.take(int(written[0]))
	}
	n := int32(binary.LittleEndian.Uint32(written))
	if n < 0 {
		return nil, errors.New("bad char in struct format")
	}
	return u.take(int(n))
}

// Merged is what Saxo told of a thing with a change of it put in: what the change says is null goes, an object is merged
// into the one of its name, anything else takes the place of what was there, a list whole. Neither is changed.
func Merged(told, change *pyjson.Object) *pyjson.Object {
	merged := told.Clone()
	for name, value := range change.All() {
		if name == "__count" {
			continue // how many there are in the list beside it, which says so itself
		}
		if value == nil {
			merged.Delete(name)
			continue
		}
		if changed, is := value.(*pyjson.Object); is {
			if there, is := merged.Get(name).(*pyjson.Object); is {
				value = Merged(there, changed)
			}
		}
		merged.Set(name, value)
	}
	return merged
}
