package loop

import (
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
)

// The events a page may have waiting: past them it is told to read the whole conversation again.
const streamQueue = 500

// Hub tells the pages that follow a conversation what happens to it. Safe for several at once.
type Hub struct {
	lock      sync.Mutex
	followers map[string]map[chan *pyjson.Object]struct{}
}

// Follow gives the events of a conversation as they come, until stop is called.
func (h *Hub) Follow(conversation string) (events <-chan *pyjson.Object, stop func()) {
	queue := make(chan *pyjson.Object, streamQueue)
	h.lock.Lock()
	defer h.lock.Unlock()
	if h.followers == nil {
		h.followers = map[string]map[chan *pyjson.Object]struct{}{}
	}
	if h.followers[conversation] == nil {
		h.followers[conversation] = map[chan *pyjson.Object]struct{}{}
	}
	h.followers[conversation][queue] = struct{}{}
	return queue, func() {
		h.lock.Lock()
		defer h.lock.Unlock()
		delete(h.followers[conversation], queue)
		if len(h.followers[conversation]) == 0 {
			delete(h.followers, conversation)
		}
	}
}

// Send tells an event to those following a conversation, without ever waiting for one.
func (h *Hub) Send(conversation string, event *pyjson.Object) {
	h.lock.Lock()
	defer h.lock.Unlock()
	for queue := range h.followers[conversation] {
		select {
		case queue <- event:
			continue
		default:
		}
		// A page that stopped reading: it reads the whole conversation again once it reads its stream again.
		for drained := false; !drained; {
			select {
			case <-queue:
			default:
				drained = true
			}
		}
		select {
		case queue <- pyjson.Obj("type", "changed"):
		default:
		}
	}
}

// Pending is what the answer under way has written so far, which the run writes and the pages read.
type Pending struct {
	lock    sync.Mutex
	on      bool
	request int
	texts   map[string]map[string]*strings.Builder // by part (text, note), then by block
	lengths map[string]map[string]int              // of each, in characters
	order   map[string][]string                    // the blocks of each, as they came
	writing *pyjson.Object
}

func (p *Pending) clear() {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.on, p.texts, p.lengths, p.order, p.writing = false, nil, nil, nil, nil
}

func (p *Pending) begin(request int) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.on, p.request, p.writing = true, request, nil
	p.texts = map[string]map[string]*strings.Builder{"text": {}, "note": {}}
	p.lengths = map[string]map[string]int{"text": {}, "note": {}}
	p.order = map[string][]string{}
}

// Snapshot is what is written so far, as {request, text, note, writing}; nil while no answer is under way.
func (p *Pending) Snapshot() *pyjson.Object {
	p.lock.Lock()
	defer p.lock.Unlock()
	if !p.on {
		return nil
	}
	part := func(name string) *pyjson.Object {
		out := &pyjson.Object{}
		for _, block := range p.order[name] {
			out.Set(block, p.texts[name][block].String())
		}
		return out
	}
	var writing any
	if p.writing != nil {
		writing = p.writing.Clone()
	}
	return pyjson.Obj("request", p.request, "text", part("text"), "note", part("note"), "writing", writing)
}

// add grows the text of a block, and gives where the piece starts, in characters.
func (p *Pending) add(part, block, piece string, length int) (offset int) {
	p.lock.Lock()
	defer p.lock.Unlock()
	if p.texts[part][block] == nil {
		p.texts[part][block] = &strings.Builder{}
		p.order[part] = append(p.order[part], block)
	}
	offset = p.lengths[part][block]
	p.texts[part][block].WriteString(piece)
	p.lengths[part][block] = offset + length
	return offset
}

// call starts the writing of a tool call's input.
func (p *Pending) call(tool any) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.writing = pyjson.Obj("tool", tool, "chars", 0)
}

// wrote grows it by so many characters, and gives the tool and the whole so far; ok is false when none is written.
func (p *Pending) wrote(length int) (tool any, chars int, ok bool) {
	p.lock.Lock()
	defer p.lock.Unlock()
	if p.writing == nil {
		return nil, 0, false
	}
	before, _ := p.writing.Get("chars").(int)
	p.writing.Set("chars", before+length)
	return p.writing.Get("tool"), before + length, true
}
