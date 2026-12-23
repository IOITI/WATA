package pytext

import (
	"fmt"
	"unicode/utf8"
)

// DecodeStrict is data.decode("utf-8"): the text, or Python's words for the first of its bytes that is no UTF-8.
func DecodeStrict(data []byte) (string, error) {
	if utf8.Valid(data) {
		return string(data), nil
	}
	at := 0
	for r, size := utf8.DecodeRune(data); r != utf8.RuneError || size > 1; r, size = utf8.DecodeRune(data[at:]) {
		at += size
	}
	// A character that breaks off is named with those of its bytes that began it well.
	size, why := 1, "invalid continuation byte"
	for at+size < len(data) && !utf8.FullRune(data[at:at+size+1]) {
		size++
	}
	switch first := data[at]; {
	case first < 0xc2 || first > 0xf4:
		why = "invalid start byte"
	case at+size == len(data):
		why = "unexpected end of data"
	}
	if size == 1 {
		return "", fmt.Errorf("'utf-8' codec can't decode byte 0x%02x in position %d: %s", data[at], at, why)
	}
	return "", fmt.Errorf("'utf-8' codec can't decode bytes in position %d-%d: %s", at, at+size-1, why)
}
