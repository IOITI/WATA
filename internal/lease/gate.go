package lease

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/plain"
)

// settled is how long a program waits at least before it starts again for a configuration that changed. One that has just
// started reads the one there is: were the digest wrong for any reason, it would otherwise start again for ever, and nothing
// would trade.
const settled = 15 * time.Second

// ErrConfig is that of a program that has to start again before it can act: config.json was replaced since it started, and
// its container still shows it the file of before.
var ErrConfig = errors.New("config.json was replaced while this program waited: it starts again to read it")

// mostOfConfig is far above what a configuration ever holds.
const mostOfConfig = 16 << 20

// Digest is that of a configuration, as State says it: "" for a file that cannot be read. The console writes it as root: what is
// no plain file there would hold the server's agent, which reads it at each step, and the lead with it.
func Digest(path string) string {
	content, err := plain.Read(path, true, mostOfConfig)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// Wait is the gate a program stands at before it does anything: it comes back once this server leads, with its lead, and at
// once on a server that is alone, with nil. config is the path of the configuration that the program reads next. say is told
// what is waited for, each time that changes. Its error is ctx's, or ErrConfig.
func Wait(ctx context.Context, config string, say func(text string)) (*Lead, error) {
	in := folder()
	if alone(in) {
		return nil, nil
	}
	return clocks{now: Clock, boot: Boot}.wait(ctx, in, config, say)
}

func (c clocks) wait(ctx context.Context, in, config string, say func(text string)) (*Lead, error) {
	began, told, digest := time.Now(), "", Digest(config)
	for {
		s, err := c.state(in)
		if s.Config != "" && s.Config != digest {
			if digest = Digest(config); s.Config != digest && time.Since(began) >= settled {
				return nil, ErrConfig
			}
		}
		if err == nil {
			return &Lead{folder: in, term: s.Term, clocks: c}, ctx.Err()
		}
		// How long ago a lead ended changes at each look: the rest of what is said does not.
		if why := reasonOf(s, err); why != told {
			told = why
			say("Waiting for the lead. " + err.Error())
		}
		if err := pause.For(ctx, lookedEvery); err != nil {
			return nil, err
		}
	}
}

// reasonOf is what a refusal is about, the same for as long as it is the same.
func reasonOf(s State, err error) string {
	if s.Leads {
		return "ended"
	}
	return err.Error()
}
