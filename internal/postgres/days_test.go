package postgres

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/rules"
)

func TestADaysResultsStandWherePythonSaysTheyStood(t *testing.T) {
	type question struct {
		Results []*reference.Float `json:"results"` // null for a position without one, which counts for 0
		Highest reference.Float    `json:"highest"`
		End     reference.Float    `json:"end"`
	}
	reference.Each(t, "stood", func(c question) error {
		results := make([]float64, len(c.Results))
		for i, one := range c.Results {
			results[i] = orZero((*float64)(one))
		}
		if got := highestStood(results); !c.Highest.Is(got) {
			return reference.Different(fmt.Sprintf("the highest of %v", results), got, c.Highest)
		}
		if got := rules.Compounded(results); !c.End.Is(got) {
			return reference.Different(fmt.Sprintf("the end of %v", results), got, c.End)
		}
		return nil
	})
}
