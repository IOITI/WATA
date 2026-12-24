package login

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

// Borrowed gives the access token that the services keep in the database, and when it ends, while it is good for longer
// than margin; "" otherwise. It only reads, for a program that runs beside the services: it takes no lock, renews
// nothing and claims no code. role is the one whose key opens the row.
func Borrowed(ctx context.Context, rows interface {
	SaxoTokens(ctx context.Context, environment string) (postgres.SaxoTokens, error)
}, environment, role string, keys vault.Keys, margin time.Duration) (token string, ends time.Time, err error) {
	row, err := rows.SaxoTokens(ctx, environment)
	if err != nil || row.Sealed == nil {
		return "", time.Time{}, err
	}
	private, err := keys.Private()
	if err != nil {
		return "", time.Time{}, err
	}
	value, err := vault.Open("saxo."+environment+".tokens", row.Sealed, role, private)
	if err != nil {
		return "", time.Time{}, err
	}
	said, _ := value.(*pyjson.Object)
	if said == nil {
		return "", time.Time{}, nil
	}
	ends = (&tokens{said: said}).ends(accessTokenLasts)
	token, _ = said.Get("access_token").(string)
	if ends.IsZero() || time.Now().UTC().Add(margin).After(ends) {
		return "", ends, nil
	}
	return token, ends, nil
}
