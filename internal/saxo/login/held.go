package login

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// WithTokens does something with the tokens as the services hold them now, the newest of the row and of the spool, under
// the lock under which they are renewed: none is renewed meanwhile. They are nil when there are none.
func (l *Login) WithTokens(ctx context.Context, do func(said *pyjson.Object) error) error {
	return l.alone(ctx, func(ctx context.Context) error {
		held, err := l.load(ctx)
		if err != nil {
			return err
		}
		if held == nil {
			return do(nil)
		}
		return do(held.said)
	})
}

// Ends are when the two tokens Saxo gave end, the zero moment for one that cannot be told.
func Ends(said *pyjson.Object) (access, refresh time.Time) {
	held := &tokens{said: said}
	return held.ends(accessTokenLasts), held.ends(refreshTokenLasts)
}
