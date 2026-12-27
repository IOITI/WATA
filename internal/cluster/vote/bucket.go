package vote

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/cluster"
)

// Place is a bucket that speaks S3, and the key that opens it.
type Place struct {
	Endpoint  string // https://<account>.r2.cloudflarestorage.com
	Region    string // auto for Cloudflare's
	Bucket    string
	Folder    string // where in the bucket, "" for its top
	KeyID     string
	SecretKey string
}

// Check refuses a place that cannot be one.
func (p Place) Check() error {
	at, err := url.Parse(p.Endpoint)
	switch {
	case err != nil || at.Scheme != "https" || at.Host == "" || at.User != nil || strings.Trim(at.Path, "/") != "" || at.RawQuery != "":
		return errors.New("The bucket's endpoint is an https address with nothing after its host.")
	case p.Region == "" || p.Bucket == "" || p.KeyID == "" || p.SecretKey == "":
		return errors.New("A bucket needs its region, its name, and the id and the secret of its key.")
	case strings.ContainsAny(p.Bucket+p.Folder, "?#%\\ \n") || strings.Contains(p.Folder, "..") || strings.Contains(p.Bucket, "/"):
		return errors.New("The bucket's name or its folder holds a character that has no place there.")
	}
	return nil
}

// String names the place without its key.
func (p Place) String() string { return p.Endpoint + "/" + p.Bucket }

// GoString is the same: a place printed whole must not give the key either.
func (p Place) GoString() string { return p.String() }

const (
	documentFile = "wata-cluster.json"
	// mostBytes is far more than a document takes.
	mostBytes = 1 << 20
	// removedWithin is how long the file of the test may take to be removed, whoever waits for the test.
	removedWithin = 10 * time.Second
)

// Bucket is a store of one file, replaced on the condition that it is still the one that was read (S3's conditional writes).
type Bucket struct {
	place Place
	http  *http.Client
	now   func() time.Time

	mu     sync.Mutex
	serial int64  // of the paper read last
	mark   string // and the mark (ETag) the bucket gave it
}

// direct are the connections to a bucket, each for one request at a time (HTTP/1.1): one that is dead ends with the request whose
// time ran out on it, and the next request opens another. All on one connection, they would all wait until the system gave it up.
func direct() http.RoundTripper {
	var one http.Protocols
	one.SetHTTP1(true)
	return &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext, Protocols: &one,
		MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second, TLSHandshakeTimeout: 10 * time.Second, DisableCompression: true,
	}
}

// NewBucket is the store of a place, over connections of its own unless a test gives others. Each request has the time its
// context gives it.
func NewBucket(p Place, transport http.RoundTripper) (*Bucket, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	if transport == nil {
		transport = direct()
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // what is signed for one address goes to no other
	}}
	return &Bucket{place: p, http: client, now: time.Now}, nil
}

func (b *Bucket) Read(ctx context.Context) (cluster.Paper, error) {
	status, mark, text, err := b.ask(ctx, http.MethodGet, documentFile, nil, nil)
	switch {
	case err != nil:
		return cluster.Paper{}, err
	case status == http.StatusNotFound && missing(text):
		return cluster.Paper{}, ErrNone
	case status != http.StatusOK:
		return cluster.Paper{}, refused(status, text)
	}
	var paper cluster.Paper
	if err := json.Unmarshal(text, &paper); err != nil || mark == "" {
		return cluster.Paper{}, errors.New("The bucket's file is no document of a cluster.")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if paper.Serial >= b.serial {
		b.serial, b.mark = paper.Serial, mark
	}
	return paper, nil
}

func (b *Bucket) Replace(ctx context.Context, expected int64, paper cluster.Paper) (cluster.Paper, error) {
	if err := follows(expected, paper); err != nil {
		return cluster.Paper{}, err
	}
	condition := http.Header{"If-None-Match": {"*"}}
	if expected > 0 {
		b.mu.Lock()
		serial, mark := b.serial, b.mark
		b.mu.Unlock()
		if serial != expected {
			stands, err := b.Read(ctx)
			if err != nil || stands.Serial != expected {
				return stands, err
			}
			b.mu.Lock()
			serial, mark = b.serial, b.mark
			b.mu.Unlock()
			if serial != expected {
				return b.Read(ctx) // replaced meanwhile
			}
		}
		condition = http.Header{"If-Match": {mark}}
	}
	text, err := json.Marshal(paper)
	if err != nil {
		return cluster.Paper{}, err
	}
	status, mark, said, err := b.ask(ctx, http.MethodPut, documentFile, condition, text)
	switch {
	case err != nil:
		return cluster.Paper{}, err
	case status == http.StatusPreconditionFailed:
		return b.Read(ctx) // another stands, or this very one, sent before
	case status != http.StatusOK:
		return cluster.Paper{}, refused(status, said)
	}
	if mark != "" {
		b.mu.Lock()
		b.serial, b.mark = paper.Serial, mark
		b.mu.Unlock()
	}
	return paper, nil
}

// Prove shows that a bucket can hold a vote, on a file of its own that it removes: above all that it does refuse a write
// that expects a file which is no longer there. A store that takes the condition and passes over it would let two servers lead.
func (b *Bucket) Prove(ctx context.Context) (err error) {
	file := "wata-check-" + rand.Text() + ".json"
	put := func(condition, value, text string) (int, string, error) {
		status, mark, said, err := b.ask(ctx, http.MethodPut, file, http.Header{condition: {value}}, []byte(text))
		if err == nil && status != http.StatusOK && status != http.StatusPreconditionFailed {
			err = refused(status, said)
		}
		return status, mark, err
	}
	status, first, err := put("If-None-Match", "*", `"first"`)
	if err != nil {
		return err
	}
	defer func() {
		limited, end := context.WithTimeout(context.WithoutCancel(ctx), removedWithin)
		defer end()
		status, _, said, gone := b.ask(limited, http.MethodDelete, file, nil, nil)
		if gone == nil && status/100 != 2 {
			gone = refused(status, said)
		}
		if err == nil && gone != nil {
			err = fmt.Errorf("The bucket can hold the vote, but the file %s of the test could not be removed: %w", file, gone)
		}
	}()
	if status != http.StatusOK || first == "" {
		return errors.New("The bucket did not take a new file, or gave no mark (ETag) for it.")
	}
	if status, _, err = put("If-None-Match", "*", `"again"`); err != nil {
		return err
	} else if status != http.StatusPreconditionFailed {
		return errors.New("The bucket wrote over a file that was to be new: it cannot hold the vote.")
	}
	status, second, err := put("If-Match", first, `"second"`)
	if err != nil {
		return err
	}
	if status != http.StatusOK || second == "" || second == first {
		return errors.New("The bucket refused to replace the file that was read, or gave the new one the same mark (ETag).")
	}
	if status, _, err = put("If-Match", first, `"outdated"`); err != nil {
		return err
	} else if status != http.StatusPreconditionFailed {
		return errors.New("The bucket took a write that expected an older file: it cannot hold the vote.")
	}
	status, mark, text, err := b.ask(ctx, http.MethodGet, file, nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK || mark != second || string(text) != `"second"` {
		return errors.New("The bucket did not give back the file just written: it cannot hold the vote.")
	}
	return nil
}

func (b *Bucket) ask(ctx context.Context, method, file string, headers http.Header, body []byte) (int, string, []byte, error) {
	path := "/" + b.place.Bucket
	if folder := strings.Trim(b.place.Folder, "/"); folder != "" {
		path += "/" + folder
	}
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(b.place.Endpoint, "/")+path+"/"+file, bytes.NewReader(body))
	if err != nil {
		return 0, "", nil, err
	}
	for name, values := range headers {
		r.Header[name] = values
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	b.place.sign(r, body, b.now())
	// A file sent compressed comes with another mark. Not signed: what stands before a storage may write this header anew.
	r.Header.Set("Accept-Encoding", "identity")
	answer, err := b.http.Do(r)
	if err != nil {
		return 0, "", nil, fmt.Errorf("The bucket does not answer: %w", err)
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(io.LimitReader(answer.Body, mostBytes+1))
	if err != nil {
		return 0, "", nil, fmt.Errorf("The bucket's answer was cut: %w", err)
	}
	if len(text) > mostBytes {
		return 0, "", nil, errors.New("The bucket's file is far too long to be the document of a cluster.")
	}
	return answer.StatusCode, answer.Header.Get("ETag"), text, nil
}

func between(text []byte, tag string) string {
	_, after, _ := strings.Cut(string(text), "<"+tag+">")
	said, _, is := strings.Cut(after, "</"+tag+">")
	if !is {
		return ""
	}
	return said
}

// missing tells a file that is not there from a bucket that is not.
func missing(text []byte) bool { return between(text, "Code") == "NoSuchKey" }

func refused(status int, text []byte) error {
	said := strings.Join(strings.Fields(between(text, "Code")+" "+between(text, "Message")), " ")
	if len(said) > 200 {
		said = said[:200]
	}
	return fmt.Errorf("The bucket refused (%d %s).", status, said)
}

// sign signs a request as Amazon's version 4 asks, which every S3 storage takes. All the headers it holds are signed.
func (p Place) sign(r *http.Request, body []byte, now time.Time) {
	digest := func(text []byte) string { sum := sha256.Sum256(text); return hex.EncodeToString(sum[:]) }
	moment := now.UTC().Format("20060102T150405Z")
	r.Header.Set("X-Amz-Date", moment)
	r.Header.Set("X-Amz-Content-Sha256", digest(body))

	names := []string{"host"}
	for name := range r.Header {
		names = append(names, strings.ToLower(name))
	}
	slices.Sort(names)
	var headers strings.Builder
	for _, name := range names {
		value := r.Header.Get(name)
		if name == "host" {
			value = r.URL.Host
		}
		headers.WriteString(name + ":" + strings.TrimSpace(value) + "\n")
	}
	signed := strings.Join(names, ";")
	canonical := strings.Join([]string{r.Method, r.URL.EscapedPath(), "", headers.String(), signed, digest(body)}, "\n")

	scope := moment[:8] + "/" + p.Region + "/s3/aws4_request"
	mac := func(key []byte, text string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(text))
		return h.Sum(nil)
	}
	key := []byte("AWS4" + p.SecretKey)
	for _, part := range strings.Split(scope, "/") {
		key = mac(key, part)
	}
	made := mac(key, "AWS4-HMAC-SHA256\n"+moment+"\n"+scope+"\n"+digest([]byte(canonical)))
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+p.KeyID+"/"+scope+", SignedHeaders="+signed+", Signature="+hex.EncodeToString(made))
}
