// Package record says how the research's conclusions held on the days after them: each forward check's candidate
// against the live configuration on the same days (the challenger board), and the track record of each family of ideas
// and each maker.
package record

import (
	"encoding/binary"

	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Against sets a challenger's days beside the champion's, each a list of [day, result %, …]; seed is that of its draws.
func Against(challengerDays, championDays []any, seed int64) *pyjson.Object {
	return paired.Against(challengerDays, championDays, seed).Object("challenger", "champion")
}

// Seed is the seed of a check's draws, the same each time it is read: the first eight bytes of its id (ASCII, as they
// are made).
func Seed(checkID any) int64 {
	word := []byte("00000000")
	copy(word, pytext.Str(checkID))
	return int64(binary.BigEndian.Uint64(word))
}

// Board is every forward check with days judged, against the champion, in the order given. Each check has its id,
// title, family, state, days ([day, result %, trades]) and champion (the live paper days kept when it was settled);
// championDays are the live paper days for a check that kept none.
func Board(checks []*pyjson.Object, championDays []any) []any {
	found := []any{}
	for _, check := range checks {
		days := check.List("days")
		if len(days) == 0 {
			continue
		}
		champion := check.List("champion")
		if len(champion) == 0 {
			champion = championDays
		}
		line := pyjson.Obj("check", check.Get("id"), "experiment", check.Get("experiment"), "title", check.Get("title"),
			"family", check.Get("family"), "state", check.Get("state"))
		for key, value := range Against(days, champion, Seed(check.Get("id"))).All() {
			line.Set(key, value)
		}
		found = append(found, line)
	}
	return found
}
