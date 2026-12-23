// Package pyrand draws what Python's random.Random draws.
//
// A backtest is never read alone: its random entries, its days drawn again, its measured fills come from seeded draws,
// and a kept run's figures rest on them. The same seed must therefore give the same draws, in the same order: the
// Mersenne Twister as CPython seeds it, and each method spending it as Python's does.
package pyrand

import (
	"crypto/sha512"
	"encoding/binary"
	"math"
	"math/bits"
	"slices"

	"github.com/IOITI/wata/internal/pynum"
)

const (
	size  = 624
	shift = 397
)

// Random is one stream of draws. It is not safe for several goroutines at once.
type Random struct {
	state [size]uint32
	next  int
}

// New is random.Random(seed) for a whole number.
func New(seed int64) *Random {
	n := uint64(seed)
	if seed < 0 {
		n = -n
	}
	return NewUnsigned(n)
}

// NewUnsigned is random.Random(seed) for a whole number that is not negative: a seed read from eight bytes of a digest
// does not fit an int64.
func NewUnsigned(n uint64) *Random {
	key := []uint32{uint32(n)}
	if n > math.MaxUint32 {
		key = append(key, uint32(n>>32))
	}
	return seeded(key)
}

// NewString is random.Random(seed) for a text: the number its UTF-8 bytes and their SHA-512 make, one after the other.
func NewString(seed string) *Random {
	digest := sha512.Sum512([]byte(seed))
	number := append([]byte(seed), digest[:]...)
	slices.Reverse(number)
	for len(number)%4 != 0 {
		number = append(number, 0)
	}
	key := make([]uint32, 0, len(number)/4)
	for len(number) > 0 {
		key = append(key, binary.LittleEndian.Uint32(number))
		number = number[4:]
	}
	for len(key) > 1 && key[len(key)-1] == 0 {
		key = key[:len(key)-1]
	}
	return seeded(key)
}

// seeded is the generator init_by_array makes of a key.
func seeded(key []uint32) *Random {
	r := &Random{next: size}
	s := &r.state
	s[0] = 19650218
	for i := 1; i < size; i++ {
		s[i] = 1812433253*(s[i-1]^s[i-1]>>30) + uint32(i)
	}
	i, j := 1, 0
	for range max(size, len(key)) {
		s[i] = (s[i] ^ (s[i-1]^s[i-1]>>30)*1664525) + key[j] + uint32(j)
		if i++; i == size {
			s[0] = s[size-1]
			i = 1
		}
		if j++; j == len(key) {
			j = 0
		}
	}
	for range size - 1 {
		s[i] = (s[i] ^ (s[i-1]^s[i-1]>>30)*1566083941) - uint32(i)
		if i++; i == size {
			s[0] = s[size-1]
			i = 1
		}
	}
	s[0] = 1 << 31
	return r
}

// word is the generator's next 32 bits.
func (r *Random) word() uint32 {
	if r.next == size {
		s := &r.state
		for i := range size {
			y := s[i]&(1<<31) | s[(i+1)%size]&(1<<31-1)
			s[i] = s[(i+shift)%size] ^ y>>1 ^ -(y&1)&0x9908b0df
		}
		r.next = 0
	}
	y := r.state[r.next]
	r.next++
	y ^= y >> 11
	y ^= y << 7 & 0x9d2c5680
	y ^= y << 15 & 0xefc60000
	return y ^ y>>18
}

// Float64 is random(): a number from 0 to 1, 1 left out.
func (r *Random) Float64() float64 {
	a, b := uint64(r.word()>>5), uint64(r.word()>>6)
	return float64(a<<26+b) / (1 << 53)
}

// Bits is getrandbits(k), for k from 1 to 64.
func (r *Random) Bits(k int) uint64 {
	if k <= 32 {
		return uint64(r.word() >> (32 - k))
	}
	low := uint64(r.word())
	return low | uint64(r.word()>>(64-k))<<32
}

// Below is a whole number from 0 to n-1, n being 1 at least: what choice, sample and shuffle are made of.
func (r *Random) Below(n int) int {
	k := bits.Len(uint(n))
	for {
		if drawn := r.Bits(k); drawn < uint64(n) {
			return int(drawn)
		}
	}
}

// Uniform is uniform(a, b).
func (r *Random) Uniform(a, b float64) float64 {
	return a + float64((b-a)*r.Float64())
}

// Choice is choice(values): one of them. It panics when there is none, as Python raises IndexError.
func Choice[T any](r *Random, values []T) T {
	if len(values) == 0 {
		panic("pyrand: Choice among nothing")
	}
	return values[r.Below(len(values))]
}

// Choices is choices(values, k=k): k of them, any one several times over.
func Choices[T any](r *Random, values []T, k int) []T {
	drawn := make([]T, k)
	n := float64(len(values))
	for i := range drawn {
		drawn[i] = values[int(float64(r.Float64()*n))]
	}
	return drawn
}

// Sample is sample(values, k): k of them, each at most once, in the order drawn. It panics when there are not as many,
// as Python raises ValueError.
func Sample[T any](r *Random, values []T, k int) []T {
	n := len(values)
	if k < 0 || k > n {
		panic("pyrand: Sample of more than there is")
	}
	drawn := make([]T, k)
	// Python takes them out of a copy, or remembers those drawn, whichever it counts as smaller: the two spend the
	// generator differently.
	copied := 21
	if k > 5 {
		copied += int(pynum.Pow(4, math.Ceil(pynum.Log(float64(3*k))/pynum.Log(4))))
	}
	if n <= copied {
		pool := slices.Clone(values)
		for i := range drawn {
			j := r.Below(n - i)
			drawn[i] = pool[j]
			pool[j] = pool[n-i-1]
		}
		return drawn
	}
	taken := make(map[int]bool, k)
	for i := range drawn {
		j := r.Below(n)
		for taken[j] {
			j = r.Below(n)
		}
		taken[j] = true
		drawn[i] = values[j]
	}
	return drawn
}

// Shuffle is shuffle(values), in place.
func Shuffle[T any](r *Random, values []T) {
	for i := len(values) - 1; i > 0; i-- {
		j := r.Below(i + 1)
		values[i], values[j] = values[j], values[i]
	}
}
