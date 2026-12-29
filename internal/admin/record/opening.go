package record

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/experiments"
)

// familiesNamed are the most families a refusal lists.
const familiesNamed = 12

// MayOpen checks what the journal itself cannot of an experiment to open, whoever opens it: its criteria bound figures that
// a run has, its cause is one that days are noted for, and its family is not one already there spelt anew, which would count
// its trials from nothing (newFamily says that it is another idea).
func MayOpen(journal interface {
	Families() ([]experiments.Family, error)
}, opening experiments.Opening, newFamily bool) error {
	figures := verdict.CriteriaFigures()
	criteria, _ := opening.Criteria.([]any)
	for _, one := range criteria {
		if criterion, is := one.(*pyjson.Object); is {
			figure := criterion.Get("figure")
			if said, is := figure.(string); !is || !slices.Contains(figures, said) {
				return refuse.NotPossiblef("%s is not a figure criteria take: one of %s", pytext.ReprOf(figure), strings.Join(figures, ", "))
			}
		}
	}
	if opening.Cause != "" && !slices.Contains(daynotes.Causes, opening.Cause) {
		return refuse.NotPossiblef("cause is one of %s", strings.Join(daynotes.Causes, ", "))
	}
	families, err := journal.Families()
	if err != nil {
		return err
	}
	names := make([]string, len(families))
	for i, one := range families {
		names[i] = one.Name
	}
	closed := experiments.CloseFamily(pytext.Strip(opening.Family), names)
	if closed == "" || newFamily {
		return nil
	}
	trials, listed := int64(0), []string{}
	for i, one := range families {
		if one.Name == closed {
			trials = one.Trials
		}
		if i < familiesNamed {
			listed = append(listed, fmt.Sprintf("%s (%d)", one.Name, one.Trials))
		}
	}
	return refuse.NotPossiblef("%s looks like the family %s (%d trials): open it in %s, or say that it is a new "+
		"family, for another idea. Families: %s", pytext.Repr(opening.Family), pytext.Repr(closed), trials, pytext.Repr(closed), strings.Join(listed, ", "))
}
