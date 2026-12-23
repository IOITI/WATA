package fetch

import (
	"encoding/binary"
	"errors"
)

// The files are LZMA1 in its "alone" form: a byte of properties, the size of the dictionary, the size of what it holds
// (all ones when the stream marks its own end), then the range-coded stream. Python reads them with liblzma's, and what
// that refuses is refused here, in the same words.
var (
	errFormat = errors.New("Input format not supported by decoder") //nolint:staticcheck // Python's words
	errData   = errors.New("Corrupt input data")                    //nolint:staticcheck // Python's words
	errEnded  = errors.New("Compressed data ended before the end-of-stream marker was reached")
)

const (
	lzmaHeader  = 13
	unknownSize = 1<<64 - 1
	mostSize    = 1 << 38 // a size beyond this is taken for no LZMA at all
	endMarker   = 1<<32 - 1
	top         = 1 << 24
)

type prob = uint16

type rangeDecoder struct {
	in        []byte
	at        int
	high, low uint32 // the range and the code
	short     bool   // the input ran out
}

func (r *rangeDecoder) normalize() {
	if r.high >= top {
		return
	}
	if r.at >= len(r.in) {
		r.short = true
		return
	}
	r.high <<= 8
	r.low = r.low<<8 | uint32(r.in[r.at])
	r.at++
}

func (r *rangeDecoder) bit(p *prob) uint32 {
	r.normalize()
	bound := (r.high >> 11) * uint32(*p)
	if r.low < bound {
		r.high = bound
		*p += (2048 - *p) >> 5
		return 0
	}
	r.high -= bound
	r.low -= bound
	*p -= *p >> 5
	return 1
}

func (r *rangeDecoder) direct(bits int) uint32 {
	var found uint32
	for range bits {
		r.normalize()
		r.high >>= 1
		var one uint32
		if r.low >= r.high {
			r.low -= r.high
			one = 1
		}
		found = found<<1 | one
	}
	return found
}

// tree reads a number of so many bits, the highest first.
func (r *rangeDecoder) tree(probs []prob, bits int) uint32 {
	m := uint32(1)
	for range bits {
		m = m<<1 | r.bit(&probs[m])
	}
	return m - 1<<bits
}

// reverse reads one, the lowest first.
func (r *rangeDecoder) reverse(probs []prob, bits int) uint32 {
	m, found := uint32(1), uint32(0)
	for i := range bits {
		one := r.bit(&probs[m])
		m = m<<1 | one
		found |= one << i
	}
	return found
}

type lengths struct {
	choice, second prob
	low, mid       [16][8]prob
	high           [256]prob
}

func (l *lengths) read(r *rangeDecoder, state int) int {
	if r.bit(&l.choice) == 0 {
		return 2 + int(r.tree(l.low[state][:], 3))
	}
	if r.bit(&l.second) == 0 {
		return 10 + int(r.tree(l.mid[state][:], 3))
	}
	return 18 + int(r.tree(l.high[:], 8))
}

type model struct {
	isMatch, isRep0Long     [12 << 4]prob
	isRep, isG0, isG1, isG2 [12]prob
	slot                    [4][64]prob
	special                 [115]prob
	align                   [16]prob
	length, repeated        lengths
	literal                 []prob
}

func newModel(lc, lp int) *model {
	m := &model{literal: make([]prob, 0x300<<(lc+lp))}
	fill := func(all ...[]prob) {
		for _, probs := range all {
			for i := range probs {
				probs[i] = 1024
			}
		}
	}
	fill(m.isMatch[:], m.isRep0Long[:], m.isRep[:], m.isG0[:], m.isG1[:], m.isG2[:], m.special[:], m.align[:], m.literal)
	for i := range m.slot {
		fill(m.slot[i][:])
	}
	for _, l := range []*lengths{&m.length, &m.repeated} {
		l.choice, l.second = 1024, 1024
		fill(l.high[:])
		for i := range l.low {
			fill(l.low[i][:], l.mid[i][:])
		}
	}
	return m
}

// distance reads how far back a match of this length begins, less one.
func (m *model) distance(r *rangeDecoder, length int) uint32 {
	slot := int(r.tree(m.slot[min(length-2, 3)][:], 6))
	if slot < 4 {
		return uint32(slot)
	}
	bits := slot>>1 - 1
	found := uint32(2|slot&1) << bits
	if slot < 14 {
		// The probabilities of the slots 4 to 13 lie one after the other, each tree numbered from 1.
		return found + r.reverse(m.special[int(found)-slot:], bits)
	}
	found += r.direct(bits-4) << 4
	return found + r.reverse(m.align[:], 4)
}

// lzmaHead reads the thirteen bytes before the stream, refusing each as soon as it is there, as liblzma does: what
// passes for a stream by chance (a page saying 503) is turned away by its first five.
func lzmaHead(raw []byte) (lc, lp, pb int, dictionary uint32, size uint64, err error) {
	if len(raw) == 0 {
		return 0, 0, 0, 0, 0, errEnded
	}
	// No properties say more than 224. (0xFD and 'L' begin an .xz and a .lz stream, which liblzma would try to read and no
	// hour is: the first says more, the second more literal bits than are taken.)
	if raw[0] > (4*5+4)*9+8 {
		return 0, 0, 0, 0, 0, errFormat
	}
	properties := int(raw[0])
	lc, lp, pb = properties%9, properties/9%5, properties/45
	if lc+lp > 4 {
		return 0, 0, 0, 0, 0, errFormat
	}
	if len(raw) < 5 {
		return 0, 0, 0, 0, 0, errEnded
	}
	dictionary = binary.LittleEndian.Uint32(raw[1:5])
	if dictionary != endMarker {
		// 2^n or 2^n + 2^(n-1), as every compressor writes it.
		d := dictionary - 1
		d |= d >> 2
		d |= d >> 3
		d |= d >> 4
		d |= d >> 8
		d |= d >> 16
		if d+1 != dictionary {
			return 0, 0, 0, 0, 0, errFormat
		}
	}
	if len(raw) < lzmaHeader {
		return 0, 0, 0, 0, 0, errEnded
	}
	size = binary.LittleEndian.Uint64(raw[5:13])
	if size != unknownSize && size >= mostSize {
		return 0, 0, 0, 0, 0, errFormat
	}
	return lc, lp, pb, dictionary, size, nil
}

// decompress reads one stream at the start of raw: what it holds, and how many of raw's bytes it took. What follows the
// stream is never read. No more than limit bytes come out: a stream that has more to say stops there. As liblzma does, it
// reads on up to the byte it has no room for, so that what is wrong before that one is still said.
func decompress(raw []byte, limit int) (out []byte, used int, err error) {
	lc, lp, pb, dictionary, size, err := lzmaHead(raw)
	if err != nil {
		return nil, 0, err
	}
	r := rangeDecoder{in: raw, at: lzmaHeader, high: 1<<32 - 1}
	for i := range 5 {
		if r.at >= len(raw) {
			return nil, 0, errEnded
		}
		if i == 0 && raw[r.at] != 0 {
			return nil, 0, errData
		}
		r.low = r.low<<8 | uint32(raw[r.at])
		r.at++
	}
	reach := (max(uint64(dictionary), 4096) + 15) &^ 15
	m := newModel(lc, lp)
	var state int
	var rep [4]uint32
	for {
		whole := size != unknownSize && uint64(len(out)) == size
		if whole { // all it said it holds: the stream ends here, or with its marker
			r.normalize()
			if r.short {
				return out, 0, errEnded
			}
			if r.low == 0 {
				return out, r.at, nil
			}
		}
		position := len(out) & (1<<pb - 1)
		var length int
		var literal byte
		written := false
		switch {
		case r.bit(&m.isMatch[state<<4|position]) == 0:
			var before byte
			if len(out) > 0 {
				before = out[len(out)-1]
			}
			context := (len(out)&(1<<lp-1))<<lc + int(before)>>(8-lc)
			probs := m.literal[0x300*context:]
			symbol := uint32(1)
			if state >= 7 && uint64(rep[0]) < min(uint64(len(out)), reach) {
				match := uint32(out[len(out)-int(rep[0])-1])
				offset := uint32(0x100)
				for symbol < 0x100 {
					match <<= 1
					expected := match & offset
					one := r.bit(&probs[offset+expected+symbol])
					symbol = symbol<<1 | one
					if one == 0 {
						offset &^= expected
					} else {
						offset &= expected
					}
				}
			}
			for symbol < 0x100 {
				symbol = symbol<<1 | r.bit(&probs[symbol])
			}
			literal, written, length = byte(symbol), true, 1
			switch {
			case state < 4:
				state = 0
			case state < 10:
				state -= 3
			default:
				state -= 6
			}
		case r.bit(&m.isRep[state]) == 0:
			rep[3], rep[2], rep[1] = rep[2], rep[1], rep[0]
			length = m.length.read(&r, position)
			state = after(state, 7, 10)
			rep[0] = m.distance(&r, length)
			if rep[0] == endMarker {
				if !r.short && size != unknownSize && !whole { // a marker before all it said it holds
					return out, 0, errData
				}
				r.normalize()
				switch {
				case r.short:
					return out, 0, errEnded
				case r.low != 0:
					return out, 0, errData
				}
				return out, r.at, nil
			}
		case len(out) == 0: // nothing to repeat: said before the rest of the symbol is read
			if r.short {
				return out, 0, errEnded
			}
			return out, 0, errData
		case r.bit(&m.isG0[state]) == 0:
			if r.bit(&m.isRep0Long[state<<4|position]) == 0 {
				state, length = after(state, 9, 11), 1
			} else {
				length = m.repeated.read(&r, position)
				state = after(state, 8, 11)
			}
		default:
			var distance uint32
			if r.bit(&m.isG1[state]) == 0 {
				distance = rep[1]
			} else {
				if r.bit(&m.isG2[state]) == 0 {
					distance = rep[2]
				} else {
					distance = rep[3]
					rep[3] = rep[2]
				}
				rep[2] = rep[1]
			}
			rep[1], rep[0] = rep[0], distance
			length = m.repeated.read(&r, position)
			state = after(state, 8, 11)
		}
		if r.short {
			return out, 0, errEnded
		}
		if !written && uint64(rep[0]) >= min(uint64(len(out)), reach) {
			return out, 0, errData
		}
		fits := length
		if size != unknownSize {
			fits = int(min(uint64(length), size-uint64(len(out))))
		}
		for range min(fits, limit-len(out)) {
			if !written {
				literal = out[len(out)-int(rep[0])-1]
			}
			out = append(out, literal)
			fits, length = fits-1, length-1
		}
		switch {
		case fits > 0: // no more room for what is left to write
			return out, 0, nil
		case length > 0: // more than the stream said it holds
			return out, 0, errData
		}
	}
}

func after(state, fromLiteral, fromMatch int) int {
	if state < 7 {
		return fromLiteral
	}
	return fromMatch
}
