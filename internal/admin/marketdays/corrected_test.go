package marketdays_test

import (
	"context"
	"testing"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/pytime"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// meanwhile is a reader whose reading lets something else be asked, once.
type meanwhile struct {
	marketdays.Reader
	do func()
}

func (m *meanwhile) Minutes(ctx context.Context, asset marketdays.Asset, start, end float64) ([]daykind.Bar, error) {
	if do := m.do; do != nil {
		m.do = nil
		do()
	}
	return m.Reader.Minutes(ctx, asset, start, end)
}

func TestWhatIsAskedAgainWhileADayIsComputedStillWaits(t *testing.T) {
	clock := at(t, "2026-11-07T12:00:00Z")
	reader := &meanwhile{}
	service, _ := kept(t, &clock, func(options *marketdays.Options) { reader.Reader, options.Reader = options.Reader, reader })
	forgotten := 0
	day, err := pytime.ParseDate("2026-10-20")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Recompute("capital/US100", &day, &day); err != nil {
		t.Fatal(err)
	}
	reader.do = func() {
		found, err := service.Recompute("capital/US100", nil, nil)
		if err != nil {
			t.Error(err)
		}
		forgotten, _ = found.Get("sessions").(int)
	}
	left, err := service.CatchUp(t.Context(), 1000)
	if err != nil {
		t.Fatal(err)
	}
	if forgotten == 0 || left != forgotten {
		t.Errorf("%d days are said to wait, of %d asked again", left, forgotten)
	}
	if left, err = service.CatchUp(t.Context(), 1000); err != nil || left != 0 {
		t.Errorf("once they are computed, %d still wait: %v", left, err)
	}
}
