package operator

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math/bits"
)

// scrypt derives a key from a password so that each try costs time and memory (RFC 7914).
func scrypt(password string, salt []byte, n, r, p, length int) ([]byte, error) {
	if n < 2 || n&(n-1) != 0 || r < 1 || p < 1 || r > 64 || p > 64 || n > 1<<20 {
		return nil, errors.New("Invalid parameter combination for n, r, p") //nolint:staticcheck // Python's words
	}
	block := 128 * r
	mixed, err := pbkdf2.Key(sha256.New, password, salt, 1, p*block)
	if err != nil {
		return nil, err
	}
	kept := make([]uint32, n*block/4)
	x, y := make([]uint32, block/4), make([]uint32, block/4)
	for i := range p {
		part := mixed[i*block : (i+1)*block]
		for j := range x {
			x[j] = binary.LittleEndian.Uint32(part[4*j:])
		}
		x, y = mixWith(kept, x, y, n)
		for j := range x {
			binary.LittleEndian.PutUint32(part[4*j:], x[j])
		}
	}
	return pbkdf2.Key(sha256.New, password, mixed, 1, length)
}

// mixWith is scryptROMix: every state it goes through is kept, then read again in an order the password decides.
func mixWith(kept, x, y []uint32, n int) (mixed, other []uint32) {
	size := len(x)
	for i := range n {
		copy(kept[i*size:], x)
		mixBlocks(y, x)
		x, y = y, x
	}
	for range n {
		at := int(x[size-16]) & (n - 1)
		for i, word := range kept[at*size : (at+1)*size] {
			x[i] ^= word
		}
		mixBlocks(y, x)
		x, y = y, x
	}
	return x, y
}

// mixBlocks is scryptBlockMix: the pieces of 64 bytes of in, each mixed with the one before it, the even ones then the
// odd ones in out.
func mixBlocks(out, in []uint32) {
	var x [16]uint32
	copy(x[:], in[len(in)-16:])
	pieces := len(in) / 16
	for i := range pieces {
		for j, word := range in[i*16 : (i+1)*16] {
			x[j] ^= word
		}
		salsa8(&x)
		copy(out[(i/2+i%2*pieces/2)*16:], x[:])
	}
}

// salsa8 is the Salsa20/8 core.
func salsa8(x *[16]uint32) {
	was := *x
	turn := func(a, b, c, d int) {
		x[b] ^= bits.RotateLeft32(x[a]+x[d], 7)
		x[c] ^= bits.RotateLeft32(x[b]+x[a], 9)
		x[d] ^= bits.RotateLeft32(x[c]+x[b], 13)
		x[a] ^= bits.RotateLeft32(x[d]+x[c], 18)
	}
	for range 4 {
		turn(0, 4, 8, 12)
		turn(5, 9, 13, 1)
		turn(10, 14, 2, 6)
		turn(15, 3, 7, 11)
		turn(0, 1, 2, 3)
		turn(5, 6, 7, 4)
		turn(10, 11, 8, 9)
		turn(15, 12, 13, 14)
	}
	for i := range x {
		x[i] += was[i]
	}
}
