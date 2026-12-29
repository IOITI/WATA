// Package portfolios keeps the portfolios, several backtest configurations on one account, and reads them from the runs those
// left: what they make together, and which configuration would complement another. Nothing here trades, and no run is made.
//
// They are kept in portfolios/portfolios.json beside the backtests, written whole with a revision, so that a change made
// meanwhile is never overwritten. The members and the shares of one that is kept never change: other shares are another
// portfolio, and another try. Claude's are marked as its own, and it removes no other.
package portfolios

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// Least and Most are how many members a portfolio has.
	Least = 2
	Most  = 4

	mostKept     = 100
	mostClaudes  = 30
	mostName     = 80
	usualCapital = 1000 // what a run starts with
	mostCapital  = 10_000_000
	mostLimit    = 100 // in percent of the account

	// Operator and Claude are who makes one.
	Operator = "operator"
	Claude   = "claude"
)

var (
	idOf            = regexp.MustCompile(`^p[0-9a-f]{8}$`)
	configurationOf = regexp.MustCompile(`^[0-9a-f]{12}$`)
)

// IsID says whether a word is the id of a portfolio.
func IsID(id string) bool { return idOf.MatchString(id) }

// Share is a member as somebody asked for it.
type Share struct {
	Configuration string
	Percent       float64 // of the account
}

// Asked is a portfolio as somebody asked for it.
type Asked struct {
	Name         string
	Members      []Share
	Capital      *float64
	Loss, Target *float64 // the limits of its day, in percent of the account; nil for none
	Experiment   string
	// Screened is how many candidates it was chosen among, 0 for one made by hand.
	Screened int64
}

// By is who asks.
type By struct{ Maker, Via string }

// checkedMembers are the members with their shares: an even one each when none is said.
func checkedMembers(asked []Share) ([]Share, error) {
	if len(asked) < Least || len(asked) > Most {
		return nil, refuse.Invalidf("A portfolio has %d to %d configurations", Least, Most)
	}
	members, whole, said := slices.Clone(asked), 0.0, 0
	for i, one := range members {
		if !configurationOf.MatchString(one.Configuration) {
			return nil, refuse.Invalidf("%s is no configuration: twelve letters and figures, as the list of configurations gives them", pytext.Repr(one.Configuration))
		}
		if slices.ContainsFunc(members[:i], func(before Share) bool { return before.Configuration == one.Configuration }) {
			return nil, refuse.Invalidf("A configuration is in a portfolio once: give it a larger share instead")
		}
		if one.Percent != 0 {
			said++
		}
		whole += one.Percent
	}
	switch {
	case said == 0:
		for i := range members {
			members[i].Percent = 100 / float64(len(members))
		}
		return members, nil
	case said < len(members) || slices.ContainsFunc(members, func(one Share) bool { return !(one.Percent > 0 && one.Percent <= 100) }):
		return nil, refuse.Invalidf("Each share is over 0 %% and 100 %% at most, or none is said and all are even")
	case whole > 100+1e-6:
		return nil, refuse.Invalidf("The shares come to over 100 %% of the account")
	}
	return members, nil
}

func checkedLimit(of *float64, what string) error {
	if of != nil && !(*of > 0 && *of <= mostLimit) {
		return refuse.Invalidf("The %s of the shared day is over 0 %% and %d %% of the account at most", what, mostLimit)
	}
	return nil
}

func checkedCapital(of *float64) (float64, error) {
	if of == nil {
		return usualCapital, nil
	}
	if !(*of >= 1 && *of <= mostCapital) || math.IsNaN(*of) {
		return 0, refuse.Invalidf("The account starts with 1 to %d €", mostCapital)
	}
	return *of, nil
}

func checkedName(name string) (string, error) {
	name = strings.Join(pytext.Fields(name), " ")
	if name == "" || pytext.Len(name) > mostName {
		return "", refuse.Invalidf("A portfolio has a name, of %d characters at most", mostName)
	}
	return name, nil
}

func (s *Service) path() string { return filepath.Join(s.Folder, "portfolios.json") }

// read gives the portfolios as they are kept, the oldest first. A file that is there and cannot be read is not taken for an
// empty one: the next change would write over it.
func (s *Service) read() ([]*pyjson.Object, error) {
	if !jsonfile.There(s.path()) {
		return nil, nil
	}
	kept, err := jsonfile.Object(s.path())
	if err != nil || kept == nil {
		return nil, refuse.NotPossiblef("The file of the portfolios cannot be read (%s): nothing is changed in it", s.path())
	}
	return kept.Objects("portfolios"), nil
}

func revisionOf(kept []*pyjson.Object) string {
	list := make([]any, len(kept))
	for i, one := range kept {
		list[i] = one
	}
	sum := sha256.Sum256(pyjson.MustMarshal(list, pyjson.Style{SortKeys: true}))
	return hex.EncodeToString(sum[:])[:16]
}

// change changes the portfolios and writes them whole. revision, when one is given, is the one the change was made from.
func (s *Service) change(revision *string, change func(kept []*pyjson.Object) ([]*pyjson.Object, error)) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	kept, err := s.read()
	if err != nil {
		return err
	}
	if revision != nil && *revision != revisionOf(kept) {
		return refuse.NotPossiblef("The portfolios changed meanwhile: read them again")
	}
	if kept, err = change(kept); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Folder, 0o755); err != nil { //nolint:gosec // as the backtests' own folders
		return err
	}
	return jsonfile.Write(s.path(), pyjson.Obj("format", 1, "portfolios", kept), pyjson.Style{Indent: 1, Unicode: true})
}

func placeOf(kept []*pyjson.Object, id string) (int, error) {
	at := slices.IndexFunc(kept, func(one *pyjson.Object) bool { return one.Text("id") == id })
	if at < 0 {
		return 0, refuse.NotFoundf("No portfolio %s", id)
	}
	return at, nil
}

func (s *Service) entry(id string) (*pyjson.Object, error) {
	kept, err := s.read()
	if err != nil {
		return nil, err
	}
	at, err := placeOf(kept, id)
	if err != nil {
		return nil, err
	}
	return kept[at], nil
}

func newID() string {
	drawn := make([]byte, 4)
	_, _ = rand.Read(drawn) // never fails
	return "p" + hex.EncodeToString(drawn)
}

func (s *Service) stamp() string { return s.Now().UTC().Format(pytime.Zulu) }

// add keeps a portfolio that was checked.
func (s *Service) add(asked Asked, by By) (*pyjson.Object, error) {
	name, err := checkedName(asked.Name)
	if err != nil {
		return nil, err
	}
	members := make([]*pyjson.Object, len(asked.Members))
	for i, one := range asked.Members {
		members[i] = pyjson.Obj("configuration", one.Configuration, "share", one.Percent)
	}
	made := pyjson.Obj("id", newID(), "name", name, "members", members, "capital", *asked.Capital, "loss_percent", pyjson.OrNull(asked.Loss),
		"target_percent", pyjson.OrNull(asked.Target), "experiment", pyjson.TextOrNull(asked.Experiment), "screened", asked.Screened,
		"made_by", by.Maker, "made_via", pyjson.TextOrNull(by.Via), "made_at", s.stamp())
	return made, s.change(nil, func(kept []*pyjson.Object) ([]*pyjson.Object, error) {
		claudes := 0
		for _, one := range kept {
			if one.Get("made_by") == Claude {
				claudes++
			}
			if strings.EqualFold(one.Text("name"), name) {
				return nil, refuse.NotPossiblef("There is a portfolio named %s already", pytext.Repr(one.Text("name")))
			}
		}
		switch {
		case len(kept) >= mostKept:
			return nil, refuse.NotPossiblef("%d portfolios are kept already: remove one first", mostKept)
		case by.Maker == Claude && claudes >= mostClaudes:
			return nil, refuse.NotPossiblef("Claude keeps %d portfolios already: remove one of them first", mostClaudes)
		}
		return append(kept, made), nil
	})
}

// Changes are what may change of a portfolio that is kept, nil for what stays.
type Changes struct {
	Name    *string
	Capital *float64
	// Limits, when they change, are both given: nil for none.
	Limits       bool
	Loss, Target *float64
}

// Change changes a portfolio's name, what it starts with, or the limits of its day.
func (s *Service) Change(id, revision string, changes Changes) error {
	return s.change(&revision, func(kept []*pyjson.Object) ([]*pyjson.Object, error) {
		at, err := placeOf(kept, id)
		if err != nil {
			return nil, err
		}
		one := kept[at]
		if changes.Name != nil {
			name, err := checkedName(*changes.Name)
			if err != nil {
				return nil, err
			}
			one.Set("name", name)
		}
		if changes.Capital != nil {
			capital, err := checkedCapital(changes.Capital)
			if err != nil {
				return nil, err
			}
			one.Set("capital", capital)
		}
		if changes.Limits {
			if err := limitsOf(changes.Loss, changes.Target); err != nil {
				return nil, err
			}
			one.Set("loss_percent", pyjson.OrNull(changes.Loss)).Set("target_percent", pyjson.OrNull(changes.Target))
		}
		return kept, nil
	})
}

func limitsOf(loss, target *float64) error {
	if err := checkedLimit(loss, "loss"); err != nil {
		return err
	}
	return checkedLimit(target, "target")
}

// Remove removes a portfolio. Claude removes only its own.
func (s *Service) Remove(id string, revision *string, by By) error {
	return s.change(revision, func(kept []*pyjson.Object) ([]*pyjson.Object, error) {
		at, err := placeOf(kept, id)
		if err != nil {
			return nil, err
		}
		if by.Maker == Claude && kept[at].Get("made_by") != Claude {
			return nil, refuse.NotPossiblef("This portfolio is the operator's: only they remove it")
		}
		return slices.Delete(kept, at, at+1), nil
	})
}
