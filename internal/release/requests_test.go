package release

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/plain"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const asksIn = "var/lib/admin/deploy/requests"

// asks leaves a request as the console does, some of what it holds changed: a value of nil is left out.
func (m *made) asks(id string, changes ...any) {
	m.t.Helper()
	request := pyjson.Obj("id", id, "version", newRelease, "containers", []any{console}, "force", false, "asked_by", "operator", "asked_at", pytime.ISO(m.now.UTC()))
	for i := 0; i < len(changes); i += 2 {
		if key := changes[i].(string); changes[i+1] == nil {
			request.Delete(key)
		} else {
			request.Set(key, changes[i+1])
		}
	}
	m.write(asksIn+"/"+id+".json", string(pyjson.MustMarshal(request, pyjson.Style{SortKeys: true})))
}

func (m *made) serves() int {
	m.t.Helper()
	served, err := m.serveRequests(m.t.Context())
	m.must(err)
	return served
}

// says is what the status says of a request: its state, and why.
func (m *made) says(id string) (string, string) {
	for _, one := range m.readStatus().Objects("requests") {
		if one.Text("id") == id {
			return one.Text("state"), one.Text("detail")
		}
	}
	return "", ""
}

func idIs(digit string) string { return strings.Repeat(digit, 32) }

func TestARequestOfTheConsoleIsTakenOutOfItsReachThenApplied(t *testing.T) {
	m := aServer(t)
	id := idIs("0")
	m.asks(id)
	// Out of the console's folder before anything of it is read.
	m.meanwhile = func(string) (*answer, error) {
		if _, err := os.Lstat(m.path(asksIn + "/" + id + ".json")); err == nil {
			t.Error("Docker is asked something while the request is still in the console's reach")
		}
		return nil, nil
	}
	if served := m.serves(); served != 1 {
		t.Error(served, "served")
	}
	if _, err := os.Lstat(filepath.Join(m.at.requests(), id+".json")); err != nil {
		t.Error("it is not kept:", err)
	}
	record := m.past()[0]
	if m.containers[console].image != onNew || record.Text("by") != "admin (operator)" || record.Text("request") != id || !m.asked("/pg_backup.sh now") {
		t.Error("the console is on", m.containers[console].image, "by", record.Text("by"), "for", record.Text("request"))
	}
	if state, _ := m.says(id); state != "done" || m.readStatus().Objects("requests")[0].Get("apply") != record.Get("id") {
		t.Error("it is said", state)
	}
	if m.serves() != 0 {
		t.Error("it is served twice")
	}
}

func TestARequestOutOfBoundsIsRefusedAndSaid(t *testing.T) {
	names := func(n int) (names []any) {
		for range n {
			names = append(names, console)
		}
		return names
	}
	at := func(m *made, ago time.Duration) string { return pytime.ISO(m.now.Add(-ago).UTC()) }
	for _, c := range []struct {
		what    string
		changes func(m *made) []any
		said    string // "" for one that is served
	}{
		{"another release", func(*made) []any { return []any{"version", oldRelease} }, "asked for '0.59.1', and the newest release here is " + newRelease},
		{"no release", func(*made) []any { return []any{"version", nil} }, "asked for None, and the newest release here is " + newRelease},
		{"what waits for nothing", func(*made) []any { return []any{"containers", []any{"trader1", console, "nobody", "nobody"}} }, "not waiting for " + newRelease + ": nobody, trader1"},
		{"no container", func(*made) []any { return []any{"containers", []any{}} }, "no container named"},
		{"too many of them", func(*made) []any { return []any{"containers", names(21)} }, "no container named"},
		{"as many as there may be", func(*made) []any { return []any{"containers", names(20)} }, ""},
		{"one that is no name", func(*made) []any { return []any{"containers", []any{console, 5}} }, "no container named"},
		{"names that are no list", func(*made) []any { return []any{"containers", console} }, "no container named"},
		{"asked long ago", func(m *made) []any { return []any{"asked_at", at(m, 10*time.Minute+time.Second)} }, "asked too long ago: ask again"},
		{"asked a while ago", func(m *made) []any { return []any{"asked_at", at(m, 10*time.Minute)} }, ""},
		{"asked later than now", func(m *made) []any { return []any{"asked_at", at(m, -11*time.Minute)} }, "asked too long ago: ask again"},
		{"asked nobody knows when", func(*made) []any { return []any{"asked_at", nil} }, "asked too long ago: ask again"},
		{"a force that is none", func(*made) []any { return []any{"force", "yes"} }, "not a request"},
		{"no force", func(*made) []any { return []any{"force", nil} }, ""},
		{"more than a request holds", func(*made) []any { return []any{"shell", "rm -rf /"} }, "not a request"},
		{"another action", func(*made) []any { return []any{"action", "reboot"} }, "not a request"},
		{"an apply by its name", func(*made) []any { return []any{"action", "apply"} }, ""},
		{"a cleanup of an apply's fields", func(*made) []any { return []any{"action", "cleanup"} }, "not a request"},
		{"another's id", func(*made) []any { return []any{"id", idIs("1")} }, "its id is not its file's name"},
	} {
		m := aServer(t)
		id := idIs("a")
		m.asks(id, c.changes(m)...)
		if served := m.serves(); served != 1 {
			t.Errorf("%s: %d served", c.what, served)
		}
		state, detail := m.says(id)
		if want := map[bool]string{true: "done", false: "refused"}[c.said == ""]; state != want || detail != c.said {
			t.Errorf("%s: %s, %q; for %s, %q", c.what, state, detail, want, c.said)
		}
		if applied := m.containers[console].image == onNew; applied != (c.said == "") {
			t.Errorf("%s: the console is on %s", c.what, m.containers[console].image)
		}
	}
}

func TestWhatIsNoRequestIsNeverFollowed(t *testing.T) {
	m := aServer(t)
	secret := filepath.Join(t.TempDir(), "secret.json")
	m.must(os.WriteFile(secret, []byte(`{"id": "x"}`), 0o600))
	folder := m.path(asksIn)
	m.write(asksIn+"/notes.txt", "mine")
	m.write(asksIn+"/"+strings.Repeat("A", 32)+".json", "{}")
	m.write(asksIn+"/"+idIs("2")+".json", "[]")
	m.write(asksIn+"/"+idIs("3")+".json", `{"id": "`+idIs("3")+`"`+strings.Repeat(" ", mostOfRequest)+"}")
	m.write(asksIn+"/"+idIs("4")+".json", strings.Repeat("[", 3000))
	m.must(os.Symlink(secret, filepath.Join(folder, idIs("1")+".json")))
	m.must(os.Symlink(secret, filepath.Join(folder, "a-link")))
	m.must(unix.Mkfifo(filepath.Join(folder, idIs("5")+".json"), 0o600))
	m.must(unix.Mkfifo(filepath.Join(folder, "a-pipe"), 0o600))
	m.must(os.Mkdir(filepath.Join(folder, idIs("6")+".json"), 0o755))
	if served := m.serves(); served != 6 {
		t.Error(served, "served, or refused")
	}
	for _, digit := range []string{"1", "2", "3", "4", "5", "6"} {
		if state, detail := m.says(idIs(digit)); state != "refused" || detail != "not a request" {
			t.Errorf("%s…: %s, %q", digit, state, detail)
		}
	}
	if text, err := os.ReadFile(secret); err != nil || string(text) != `{"id": "x"}` {
		t.Error("what a link led to is touched:", err)
	}
	// A link and a file are removed; a pipe and a folder are none of its own to remove.
	left, _ := os.ReadDir(folder)
	var names []string
	for _, one := range left {
		names = append(names, one.Name())
	}
	if want := []string{idIs("5") + ".json", idIs("6") + ".json", "a-pipe"}; !slices.Equal(names, want) {
		t.Error("left in the console's folder:", names)
	}
	// None of them keeps the next from being served.
	m.asks(idIs("0"))
	if m.serves(); m.containers[console].image != onNew {
		t.Error("the next request is not served")
	}
}

// The console writes var/lib/admin, and five services mount var/lib whole: any part of the way may be made a link to another
// folder of the server.
func TestARequestsFolderMadeALinkIsNeverEntered(t *testing.T) {
	for _, replaced := range []string{asksIn, "var/lib/admin/deploy", "var/lib/admin", "var/lib", "var"} {
		m := aServer(t)
		elsewhere := t.TempDir()
		within := strings.TrimPrefix(asksIn, replaced)
		m.must(os.MkdirAll(elsewhere+within, 0o755))
		request := filepath.Join(elsewhere+within, idIs("2")+".json")
		m.must(os.WriteFile(request, []byte("{}"), 0o600))
		m.must(os.WriteFile(filepath.Join(elsewhere+within, "a.dump"), []byte("a dump"), 0o600))
		m.must(os.RemoveAll(m.path(replaced)))
		m.must(os.MkdirAll(filepath.Dir(m.path(replaced)), 0o755))
		m.must(os.Symlink(elsewhere, m.path(replaced)))
		if served := m.serves(); served != 0 || len(m.calls) > 0 {
			t.Errorf("%s made a link: %d served", replaced, served)
		}
		if left, err := os.ReadDir(elsewhere + within); err != nil || len(left) != 2 {
			t.Errorf("%s made a link: %d files are left where it led", replaced, len(left))
		}
		if want := "The admin's requests folder (" + m.path(asksIn) + ") is not a plain folder ("; len(m.lines) != 1 || !strings.HasPrefix(m.lines[0], want) {
			t.Errorf("%s made a link: it said %q", replaced, m.lines)
		}
	}
	m := aServer(t)
	if served := m.serves(); served != 0 || len(m.lines) > 0 {
		t.Error("without a folder:", served, "served, and it said", m.lines)
	}
}

func TestRequestsAreServedInTheOrderTheyWereAsked(t *testing.T) {
	m := aServer(t)
	m.changes(services[engine], services["price_recorder1"])
	m.now = marketClosed
	for i, one := range []struct{ digit, container string }{{"3", engine}, {"1", console}, {"2", "price_recorder1"}} {
		m.asks(idIs(one.digit), "containers", []any{one.container})
		at := time.Unix(int64(1000+i/2), 0) // the last two at the same moment: by their names then
		m.must(os.Chtimes(m.path(asksIn+"/"+idIs(one.digit)+".json"), at, at))
	}
	if m.serves(); !slices.Equal(m.remade(), []string{console, engine, "price_recorder1"}) {
		t.Error("served in this order:", m.remade())
	}
	var ids []string
	for _, one := range m.readStatus().Objects("requests") {
		ids = append(ids, one.Text("id")[:1])
	}
	if !slices.Equal(ids, []string{"2", "3", "1"}) {
		t.Error("the status has them in this order, the last first:", ids)
	}
}

func TestARequestThatFailsOnTheWayIsSaidAndTheNextServed(t *testing.T) {
	m := aServer(t)
	m.asks(idIs("1"))
	m.asks(idIs("2"))
	m.must(os.Chtimes(m.path(asksIn+"/"+idIs("1")+".json"), time.Unix(1, 0), time.Unix(1, 0)))
	m.meanwhile = func(words string) (*answer, error) {
		if strings.HasPrefix(words, "ps -a") {
			m.meanwhile = nil
			return nil, &os.PathError{Op: "exec", Path: "docker", Err: unix.EAGAIN}
		}
		return nil, nil
	}
	if served := m.serves(); served != 2 {
		t.Error(served, "served")
	}
	if state, detail := m.says(idIs("1")); state != "refused" || detail != "watadeploy failed on it (BlockingIOError): see watadeploy-requests.service's log" {
		t.Errorf("the first is %s: %q", state, detail)
	}
	if state, _ := m.says(idIs("2")); state != "done" {
		t.Error("the second is", state)
	}
	// Ctrl+C ends the whole.
	m = aServer(t)
	m.asks(idIs("1"))
	m.meanwhile = func(string) (*answer, error) { return nil, context.Canceled }
	if _, err := m.serveRequests(t.Context()); !errors.Is(err, context.Canceled) {
		t.Error("stopped by hand, it says", err)
	}
}

func TestTheConsoleMayAskForACleanupAndNothingElseOfIt(t *testing.T) {
	m := aServer(t)
	id := idIs("3")
	m.asks(id, "action", "cleanup", "version", nil, "containers", nil, "force", nil, "asked_by", "the Disk page")
	m.serves()
	status := m.readStatus()
	if state, detail := m.says(id); state != "done" || status.Objects("requests")[0].Get("cleanup") != status.In("cleanup").Get("id") {
		t.Errorf("it is %s: %q", state, detail)
	}
	if by := status.In("cleanup").Text("by"); by != "admin (the Disk page)" || status.In("cleanup").Text("request") != id || !m.asked("builder prune") {
		t.Error("the cleanup is said by", by)
	}
	if len(m.remade()) > 0 {
		t.Error("a cleanup made again", m.remade())
	}
	m.asks(idIs("4"), "action", "cleanup", "version", nil, "containers", nil, "force", nil, "asked_at", "2027-01-15T07:00:00+00:00")
	m.serves()
	if state, detail := m.says(idIs("4")); state != "refused" || detail != "asked too long ago: ask again" {
		t.Errorf("one asked long ago is %s: %q", state, detail)
	}
}

func TestWhoAsksIsCutShort(t *testing.T) {
	for _, c := range []struct {
		by   any
		want string
	}{{"operator", "admin (operator)"}, {nil, "admin (the admin)"}, {"", "admin (the admin)"}, {strings.Repeat("é", 100), "admin (" + strings.Repeat("é", 80) + ")"}} {
		if got := askedBy(pyjson.Obj("asked_by", c.by)); got != c.want {
			t.Errorf("%v: %s", c.by, got)
		}
	}
}

func TestTheLastFiftyRequestsAreKept(t *testing.T) {
	m := aServer(t)
	for i := range 60 {
		name := "release/requests/" + strconv.Itoa(100+i) + ".json"
		m.write(name, "{}")
		at := time.Unix(int64(1000-i), 0) // the first is the newest
		m.must(os.Chtimes(m.path(name), at, at))
	}
	m.must(os.MkdirAll(m.path(asksIn), 0o755))
	m.serves()
	kept, _ := os.ReadDir(m.at.requests())
	if len(kept) != requestsKept || kept[0].Name() != "100.json" || kept[49].Name() != "149.json" {
		t.Error(len(kept), "kept, from", kept[0].Name(), "to", kept[len(kept)-1].Name())
	}
}

// What a container writes is opened as a plain file, and no larger than any of them is.
func TestOnlyAPlainFileIsRead(t *testing.T) {
	folder := t.TempDir()
	at := func(name string) string { return filepath.Join(folder, name) }
	for name, text := range map[string]string{"plain": "{}", "most": strings.Repeat(" ", mostRead), "more": strings.Repeat(" ", mostRead+1), "none": ""} {
		if err := os.WriteFile(at(name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		os.Symlink(at("plain"), at("link")), os.Mkdir(at("folder"), 0o755), unix.Mkfifo(at("pipe"), 0o600), os.Symlink(at("pipe"), at("link to a pipe")),
		os.Symlink("/dev/zero", at("link to a device")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name   string
		follow bool
		length int // -1 for one that is not read
	}{
		{"plain", false, 2}, {"plain", true, 2}, {"none", false, 0}, {"link", false, -1}, {"link", true, 2}, {"folder", true, -1}, {"pipe", false, -1},
		{"link to a pipe", true, -1}, {"link to a device", true, -1}, {"most", false, mostRead}, {"more", false, -1}, {"absent", true, -1},
	} {
		got := readPlain(at(c.name), c.follow)
		if (got == nil) != (c.length < 0) || got != nil && len(got) != c.length {
			t.Errorf("%s, followed or not (%v): %d bytes, for %d", c.name, c.follow, len(got), c.length)
		}
	}
	if _, err := objectIn(at("plain"), false); err != nil {
		t.Error(err)
	}
	if err := os.WriteFile(at("deep"), []byte(strings.Repeat("[", 20000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := objectIn(at("deep"), false); !errors.Is(err, pyjson.ErrTooDeep) {
		t.Error("one whose parts hold one another too far down says", err)
	}
	if _, err := plain.Folder(folder, "folder"); err != nil {
		t.Error("a folder in another:", err)
	}
	if _, err := plain.Folder(folder, "absent"); !errors.Is(err, fs.ErrNotExist) {
		t.Error("one that is not there:", err)
	}
	if _, err := plain.Folder(folder, "plain"); err == nil || pytext.OSError(err) == "" {
		t.Error("a file taken for a folder:", err)
	}
}
