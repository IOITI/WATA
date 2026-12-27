package vote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
)

// storage stands in for a bucket. It can lose its answers, once it did what it was asked, or pass over the conditions.
type storage struct {
	mu       sync.Mutex
	files    map[string]string
	loses    func(r *http.Request) bool
	careless string // a header it passes over
	asked    []string
}

func (s *storage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.Method+" "+r.URL.Path)
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=id/") {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "<Error><Code>AccessDenied</Code><Message>Access\nDenied</Message></Error>")
		return
	}
	mark := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return `"` + hex.EncodeToString(sum[:8]) + `"`
	}
	text, there := s.files[r.URL.Path]
	switch r.Method {
	case http.MethodGet:
		if !there {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "<Error><Code>NoSuchKey</Code></Error>")
			return
		}
		w.Header().Set("ETag", mark(text))
		fmt.Fprint(w, text)
	case http.MethodDelete:
		delete(s.files, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		match, none := r.Header.Get("If-Match"), r.Header.Get("If-None-Match")
		if (match != "" && s.careless != "If-Match" && (!there || match != mark(text))) || (none == "*" && s.careless != "If-None-Match" && there) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		s.files[r.URL.Path] = string(body)
		if s.loses != nil && s.loses(r) {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("ETag", mark(string(body)))
	}
}

func bucketOf(t *testing.T, s *storage) func() Store {
	t.Helper()
	if s.files == nil {
		s.files = map[string]string{}
	}
	at := httptest.NewTLSServer(s)
	t.Cleanup(at.Close)
	return func() Store {
		b, err := NewBucket(Place{Endpoint: at.URL, Region: "auto", Bucket: "votes", Folder: "wata", KeyID: "id", SecretKey: "secret"}, at.Client().Transport)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
}

func paper(serial int64, by string) cluster.Paper {
	return cluster.Paper{Serial: serial, Text: by, Signature: "s"}
}

// Amazon's own example of its signature: "GET Object" of "Authenticating Requests: Using the Authorization Header".
func TestARequestIsSignedAsAmazonsExample(t *testing.T) {
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Range", "bytes=0-9")
	Place{Region: "us-east-1", KeyID: "AKIAIOSFODNN7EXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}.sign(r, nil, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	if said := r.Header.Get("Authorization"); !strings.HasSuffix(said, "SignedHeaders=host;range;x-amz-content-sha256;x-amz-date, Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41") {
		t.Error(said)
	}
}

func TestAWriteWhoseAnswerIsLostIsFoundAgain(t *testing.T) {
	s := &storage{}
	b := bucketOf(t, s)()
	if _, err := b.Replace(t.Context(), 0, paper(1, "a")); err != nil {
		t.Fatal(err)
	}
	s.loses = func(*http.Request) bool { return true }
	if _, err := b.Replace(t.Context(), 1, paper(2, "a's")); err == nil {
		t.Fatal("an answer that never came is taken for one")
	}
	s.loses = nil
	// Sent again, the same: it stands already.
	if stands, err := b.Replace(t.Context(), 1, paper(2, "a's")); err != nil || stands.Text != "a's" {
		t.Errorf("%+v, %v", stands, err)
	}
	if stands, err := b.Replace(t.Context(), 2, paper(3, "a's next")); err != nil || stands.Text != "a's next" {
		t.Errorf("%+v, %v", stands, err)
	}
}

func TestABucketIsProvenBeforeItHoldsTheVote(t *testing.T) {
	s := &storage{}
	if err := bucketOf(t, s)().(*Bucket).Prove(t.Context()); err != nil {
		t.Error(err)
	}
	if len(s.files) > 0 {
		t.Errorf("left behind: %v", s.files)
	}
	for _, header := range []string{"If-Match", "If-None-Match"} {
		err := bucketOf(t, &storage{careless: header})().(*Bucket).Prove(t.Context())
		if err == nil || !strings.Contains(err.Error(), "cannot hold the vote") {
			t.Errorf("a bucket that passes over %s: %v", header, err)
		}
	}
}

func TestWhatTheBucketRefusesIsSaidWithoutTheKey(t *testing.T) {
	b := bucketOf(t, &storage{})().(*Bucket)
	b.place.KeyID = "other"
	_, err := b.Read(t.Context())
	if err == nil || err.Error() != "The bucket refused (403 AccessDenied Access Denied)." {
		t.Errorf("%v", err)
	}
	if said := fmt.Sprintf("%v %+v %#v", b.place, b.place, b.place); strings.Contains(said, "secret") {
		t.Error(said)
	}
}

func TestABucketThatIsNotThereIsNotAnEmptyOne(t *testing.T) {
	at := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, "<Error><Code>NoSuchBucket</Code></Error>")
	}))
	defer at.Close()
	b, err := NewBucket(Place{Endpoint: at.URL, Region: "auto", Bucket: "votes", KeyID: "id", SecretKey: "secret"}, at.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Read(t.Context()); err == nil || errors.Is(err, ErrNone) {
		t.Errorf("%v", err)
	}
}

func TestAPlaceThatCannotBeOne(t *testing.T) {
	good := Place{Endpoint: "https://x.example", Region: "auto", Bucket: "votes", KeyID: "id", SecretKey: "secret"}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]func(*Place){
		"not over TLS": func(p *Place) { p.Endpoint = "http://x.example" },
		"a path":       func(p *Place) { p.Endpoint += "/votes" },
		"a password":   func(p *Place) { p.Endpoint = "https://a:b@x.example" },
		"no region":    func(p *Place) { p.Region = "" },
		"no key":       func(p *Place) { p.SecretKey = "" },
		"a query":      func(p *Place) { p.Bucket = "votes?x" },
		"another's":    func(p *Place) { p.Folder = "../x" },
	} {
		p := good
		change(&p)
		if p.Check() == nil {
			t.Errorf("%s: taken", what)
		}
	}
}

// What both stores promise.
func holdsOnePaper(t *testing.T, stores ...Store) {
	t.Helper()
	ctx, end := context.WithTimeout(t.Context(), 60*time.Second)
	defer end()
	if _, err := stores[0].Read(ctx); !errors.Is(err, ErrNone) {
		t.Fatalf("%v", err)
	}
	if _, err := stores[0].Replace(ctx, 4, paper(6, "x")); err == nil {
		t.Error("a paper that does not follow is taken")
	}
	// Each writes as fast as it can: a serial is won by one alone, and all see the same.
	const each = 15
	won := make([][]int64, len(stores))
	var all sync.WaitGroup
	for i, store := range stores {
		all.Go(func() {
			name := string(rune('a' + i))
			for len(won[i]) < each {
				stands, err := store.Read(ctx)
				if err != nil && !errors.Is(err, ErrNone) {
					t.Errorf("%s: %v", name, err)
					return
				}
				mine := paper(stands.Serial+1, fmt.Sprintf("%s%d", name, stands.Serial+1))
				got, err := store.Replace(ctx, stands.Serial, mine)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					return
				}
				if got == mine {
					won[i] = append(won[i], mine.Serial)
				} else if got.Serial < mine.Serial {
					t.Errorf("%s was refused %d for %d", name, mine.Serial, got.Serial)
				}
			}
		})
	}
	all.Wait()
	by := map[int64]int{}
	for i, serials := range won {
		for _, serial := range serials {
			if other, taken := by[serial]; taken {
				t.Errorf("serial %d was won by %d and %d", serial, other, i)
			}
			by[serial] = i
		}
	}
	for _, store := range stores {
		if stands, err := store.Read(ctx); err != nil || stands.Serial != int64(each*len(stores)) {
			t.Errorf("%+v, %v", stands, err)
		}
	}
}

func TestABucketHoldsOnePaper(t *testing.T) {
	open := bucketOf(t, &storage{})
	holdsOnePaper(t, open(), open(), open())
}

// A connection whose other end is gone without a word: what was asked on it runs out of time, and the next request must not wait
// on the same one.
func TestADeadConnectionToTheBucketIsLeftWithItsRequest(t *testing.T) {
	s, stuck := &storage{files: map[string]string{}}, make(chan struct{})
	defer close(stuck)
	var mu sync.Mutex
	dead := map[string]bool{}
	at := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gone := dead[r.RemoteAddr]
		mu.Unlock()
		if gone {
			<-stuck
		}
		s.ServeHTTP(w, r)
	}))
	at.EnableHTTP2 = true
	at.StartTLS()
	defer at.CloseClientConnections()
	transport := direct().(*http.Transport)
	transport.TLSClientConfig = at.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	transport.TLSClientConfig.NextProtos = nil
	var from string
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := new(net.Dialer).DialContext(ctx, network, address)
		if err == nil {
			from = c.LocalAddr().String()
		}
		return c, err
	}
	b, err := NewBucket(Place{Endpoint: at.URL, Region: "auto", Bucket: "votes", KeyID: "id", SecretKey: "secret"}, transport)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Replace(t.Context(), 0, paper(1, "a")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	dead[from] = true
	mu.Unlock()
	limited, end := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer end()
	if _, err := b.Read(limited); err == nil {
		t.Fatal("this connection is not dead")
	}
	again, over := context.WithTimeout(t.Context(), 5*time.Second)
	defer over()
	if stands, err := b.Read(again); err != nil || stands.Text != "a" {
		t.Errorf("%+v, %v", stands, err)
	}
}
