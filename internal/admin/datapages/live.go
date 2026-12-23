package datapages

import (
	"fmt"
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

const (
	// How long the stream of an asset waits for a message before looking whether the browser left, and how often it writes
	// something when the prices are quiet (a closed market), so that no proxy takes it for dead.
	livePoll      = time.Second
	liveKeepAlive = 15 * time.Second
)

// How the live stream writes a message: as json.dumps with no space does.
var framed = pyjson.Style{Compact: true, Default: isoDates}

func (p *Pages) live(r *http.Request, in *assetAddress) (any, error) {
	provider, err := providers.Checked(in.Provider)
	if err != nil {
		return nil, err
	}
	if provider != providers.Capital {
		return nil, refuse.NotFoundf("Only the prices of the Capital.com feed are followed live")
	}
	epic, err := providers.CapitalEpic(in.Key)
	if err != nil {
		return nil, err
	}
	if !p.Live.Available() {
		return nil, web.Refuse(http.StatusServiceUnavailable, "Live prices are not available")
	}
	ref := providers.Ref(providers.Capital, epic)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { p.follow(w, r, ref) }), nil
}

// follow writes what is said of an asset as server-sent events, for as long as the session lasts.
func (p *Pages) follow(w http.ResponseWriter, r *http.Request, ref string) {
	queue := p.Live.Subscribe(ref)
	defer p.Live.Unsubscribe(ref, queue)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no") // not to be held back by a proxy on the way
	send := http.NewResponseController(w)
	write := func(text string) bool {
		_, err := w.Write([]byte(text))
		return err == nil && send.Flush() == nil
	}
	frame := func(kind string, message *pyjson.Object) bool {
		data, err := pyjson.Marshal(message, framed)
		return err == nil && write(fmt.Sprintf("event: %s\ndata: %s\n\n", kind, data))
	}
	first := pyjson.Obj("server_ms", p.now().UnixMilli())
	for key, value := range p.Live.Snapshot(ref).All() {
		first.Set(key, value)
	}
	if !write("retry: 2000\n\n") || !frame("snapshot", first) {
		return
	}
	look := time.NewTicker(livePoll)
	defer look.Stop()
	quiet := time.Now()
	for p.Desk.StillSignedIn(r) {
		select {
		case <-r.Context().Done():
			return
		case message := <-queue:
			said := &pyjson.Object{}
			for key, value := range message.All() {
				said.Set(key, value)
			}
			kind, _ := message.Get("type").(string)
			if !frame(kind, said.Set("sx", p.now().UnixMilli())) {
				return
			}
		case <-look.C:
			if time.Since(quiet) < liveKeepAlive {
				continue
			}
			if !write(": keep-alive\n\n") {
				return
			}
		}
		quiet = time.Now()
	}
}
