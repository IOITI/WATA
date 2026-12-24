package protocol

import (
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestABodyThatIsNoJSONIsSaidSoInTheReadersWords(t *testing.T) {
	reference.Each(t, "broken", func(q struct{ Body, Said string }) error {
		var body []byte
		for _, one := range q.Body { // a byte each
			body = append(body, byte(one))
		}
		if got := unreadable(body); got != q.Said {
			return reference.Different(q.Body[:min(len(q.Body), 80)], got, q.Said)
		}
		return nil
	})
}
