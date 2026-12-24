package login

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// tokens are what Saxo said with the tokens it gave last, kept whole, and the generation they are of.
type tokens struct {
	said       *pyjson.Object
	generation int64
}

// What is read of them. date_saved is WATA's: the moment they were given, by the clock of the containers, which is UTC's.
const (
	accessTokenLasts  = "expires_in"
	refreshTokenLasts = "refresh_token_expires_in"
	savedAt           = "date_saved"
)

// A token is not used any more so long before its end.
const (
	accessMargin  = 2 * time.Minute
	refreshMargin = time.Minute
)

// fresh is the token of the requests while it may still be used, "" otherwise.
func (l *Login) fresh(held *tokens) (string, error) {
	if held == nil || !pyjson.Truthy(held.said.Get("access_token")) || l.distrusts(held) {
		return "", nil
	}
	if over, err := l.over(held, accessTokenLasts, accessMargin); over || err != nil {
		return "", err
	}
	return pytext.Str(held.said.Get("access_token")), nil
}

// over says whether one of the tokens is past its end, less a margin. It is when nothing says when that is.
func (l *Login) over(held *tokens, lasts string, margin time.Duration) (bool, error) {
	missing, said := "Token data is missing or incomplete, considered expired", "Token wanted expiration time"
	if lasts == refreshTokenLasts {
		missing, said = "Refresh "+missing, "Refresh token wanted expiration time"
	}
	if !held.said.Has(savedAt) || !held.said.Has(lasts) {
		l.log.Debug(missing)
		return true, nil
	}
	end, err := held.end(lasts)
	if err != nil {
		return false, err
	}
	end = end.Add(-margin)
	now := pytime.Now()
	l.log.Debug(fmt.Sprintf("%s: %s, current time: %s", said, onTheWall(end), onTheWall(now)))
	return now.After(end), nil
}

// end is when one of the tokens ends, as Saxo said when it gave them.
func (t *tokens) end(lasts string) (time.Time, error) {
	text, is := t.said.Get(savedAt).(string)
	if !is {
		return time.Time{}, errors.New("fromisoformat: argument must be str")
	}
	saved, _, err := pytime.Parse(text)
	if err != nil {
		return time.Time{}, err
	}
	seconds, is := pyjson.Real(t.said.Get(lasts))
	if !is {
		return time.Time{}, fmt.Errorf("unsupported operand type(s) for -: '%s' and 'int'", pyjson.TypeName(t.said.Get(lasts)))
	}
	return saved.Add(time.Duration(seconds * float64(time.Second))), nil
}

// ends is the same for the row, the zero moment when it cannot be told.
func (t *tokens) ends(lasts string) time.Time {
	end, err := t.end(lasts)
	if err != nil {
		return time.Time{}
	}
	return end
}

// onTheWall is a moment as a text of Python's without its zone.
func onTheWall(moment time.Time) string { return strings.Replace(pytime.ISONaive(moment), "T", " ", 1) }
