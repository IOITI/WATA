package broker

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestAnOrdersPositionIsLookedForAsLongAsPythonLooks(t *testing.T) {
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	reference.Each(t, "looks", func(q struct {
		Tries *int
		Waits []time.Duration
	}) error {
		var set any
		if q.Tries != nil {
			set = pyjson.Obj("max_retries", int64(*q.Tries), "retry_sleep_seconds", int64(1))
		}
		c.Lay("trade.config.general.retry_config", set)
		if waits, err := looksFor(c); err != nil || !slices.Equal(waits, q.Waits) {
			return reference.Different(fmt.Sprint(set), fmt.Sprint(waits, err), fmt.Sprint(q.Waits))
		}
		return nil
	})
}
