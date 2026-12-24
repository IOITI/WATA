package sampling

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/pyjson"
)

const gb, mb = int64(1_000_000_000), int64(1_000_000)

var start = time.Date(2026, 11, 17, 7, 7, 0, 0, time.UTC)

func sampled(at time.Time, available int64) *pyjson.Object {
	return pyjson.Obj("at", at.Format("2006-01-02T15:04:05+00:00"), "filesystems",
		[]any{pyjson.Obj("wata", true, "total", 96*gb, "available", available, "used", 0)})
}

func text(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func line(at time.Time) string { return string(pyjson.MustMarshal(sampled(at, gb), compact)) + "\n" }

func keep(t *testing.T, own string, sample *pyjson.Object, from string) *pyjson.Object {
	t.Helper()
	latest, err := Keep(own, sample, from)
	if err != nil {
		t.Fatal(err)
	}
	return latest
}

func count(path string) int { return len(disk.ReadSamples(path)) }

func TestFourteenDaysAreKeptAndTheNewestSaysThePace(t *testing.T) {
	own := filepath.Join(t.TempDir(), "disk")
	var latest *pyjson.Object
	for hours := int64(0); hours < 16*24; hours += 6 {
		latest = keep(t, own, sampled(start.Add(time.Duration(hours)*time.Hour), 80*gb-hours*50*mb), "")
	}
	if n := count(filepath.Join(own, disk.SamplesFile)); n != 14*4+1 {
		t.Error("kept", n)
	}
	trend := latest.In("trend")
	if got := string(pyjson.MustMarshal(trend, pyjson.Style{})); got != `{"available_per_day": -1200000000, "over_days": 14.0, "samples": 57}` {
		t.Error(got)
	}
	if written := text(t, filepath.Join(own, disk.LatestFile)); written != string(pyjson.MustMarshal(latest, compact)) {
		t.Error("latest.json holds", written)
	}
	if left, _ := filepath.Glob(filepath.Join(own, ".*.part")); left != nil {
		t.Error(left)
	}
	if info, err := os.Stat(own); err != nil || info.Mode().Perm() != 0o700 {
		t.Error("the collector's folder is its own", info.Mode())
	}
}

func TestUnderADayOfSamplesNoPaceIsSaid(t *testing.T) {
	own := t.TempDir()
	var latest *pyjson.Object
	for hours := range 3 {
		latest = keep(t, own, sampled(start.Add(time.Duration(hours)*time.Hour), gb-int64(hours)*mb), "")
	}
	if pace := latest.In("trend").Get("available_per_day"); pace != nil {
		t.Error(pace)
	}
}

func TestWhatIsNoPlainFileIsNeverReadNorWrittenThrough(t *testing.T) {
	place := t.TempDir()
	own, readers, victim := filepath.Join(place, "own"), filepath.Join(place, "readers"), filepath.Join(place, "victim")
	put(t, victim, line(start.Add(-time.Hour)))
	untouched := text(t, victim)
	for _, folder := range []string{own, readers} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// A link where the collector's samples should be is not read, and the readers' are not taken in its place.
	put(t, filepath.Join(readers, disk.SamplesFile), line(start.Add(-2*time.Hour)))
	if err := os.Symlink(victim, filepath.Join(own, disk.SamplesFile)); err != nil {
		t.Fatal(err)
	}
	keep(t, own, sampled(start, gb), readers)
	if n := count(filepath.Join(own, disk.SamplesFile)); n != 1 || text(t, victim) != untouched {
		t.Error("read through a link, or written", n)
	}

	// A link left where the readers read is replaced by a file.
	for _, name := range []string{disk.SamplesFile, disk.LatestFile} {
		if err := os.RemoveAll(filepath.Join(readers, name)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, filepath.Join(readers, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Publish(own, readers); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(readers, disk.LatestFile)); err != nil || !info.Mode().IsRegular() || text(t, victim) != untouched {
		t.Error("written through a link", err)
	}

	// A pipe holds nobody, a link is not followed, when the readers' samples are taken over.
	for _, leave := range []func(string) error{
		func(path string) error { return syscall.Mkfifo(path, 0o600) },
		func(path string) error { return os.Symlink(victim, path) },
	} {
		fresh, from := filepath.Join(t.TempDir(), "own"), t.TempDir()
		if err := leave(filepath.Join(from, disk.SamplesFile)); err != nil {
			t.Fatal(err)
		}
		done := false
		go func() {
			time.Sleep(5 * time.Second)
			if !done {
				panic("held by what is no file")
			}
		}()
		keep(t, fresh, sampled(start, gb), from)
		done = true
		if n := count(filepath.Join(fresh, disk.SamplesFile)); n != 1 {
			t.Error("read", n)
		}
	}
}

func TestAPipeLeftForTheNewestSampleHoldsNobody(t *testing.T) {
	folder := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(folder, disk.LatestFile), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan *pyjson.Object, 1)
	go func() { done <- newest(folder) }()
	select {
	case found := <-done:
		if found != nil {
			t.Error(found)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("held by a pipe")
	}
}

func TestAFolderThatIsALinkIsNeverEntered(t *testing.T) {
	place := t.TempDir()
	elsewhere, link := filepath.Join(place, "elsewhere"), filepath.Join(place, "link")
	put(t, filepath.Join(elsewhere, disk.LatestFile), line(start))
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Keep(link, sampled(start, gb), ""); err == nil {
		t.Error("kept through a link")
	}
	own := filepath.Join(place, "own")
	keep(t, own, sampled(start, gb), link)
	if count(filepath.Join(own, disk.SamplesFile)) != 1 {
		t.Error("imported through a link")
	}
	if err := Publish(own, link); err == nil {
		t.Error("published through a link")
	}
	if err := Publish(link, filepath.Join(place, "to")); err == nil {
		t.Error("published from a link")
	}
	if newest(link) != nil {
		t.Error("shown through a link")
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 1 {
		t.Error("something was written elsewhere")
	}
}

func TestAFileThatIsTooLargeOrNotNewIsLeftAlone(t *testing.T) {
	place := t.TempDir()
	held, err := enter(place)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	large, err := os.Create(filepath.Join(place, "large"))
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate(mostRead + 1); err != nil {
		t.Fatal(err)
	}
	if _, found := held.read("large"); found {
		t.Error("read what no file of samples comes near")
	}
	if err := large.Truncate(mostRead); err != nil {
		t.Fatal(err)
	}
	_ = large.Close()
	if content, found := held.read("large"); !found || len(content) != mostRead {
		t.Error("the largest was not read")
	}
	// What is written is new, of the mode the readers can read.
	syscall.Umask(0o022)
	if err := held.write("said", "words"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(place, "said")); err != nil || info.Mode().Perm() != 0o644 {
		t.Error(info.Mode(), err)
	}
	if err := os.Mkdir(filepath.Join(place, "taken"), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(place, "taken", "inside"), "")
	if err := held.write("taken", "words"); err == nil {
		t.Error("renamed over a folder")
	}
	if left, _ := filepath.Glob(filepath.Join(place, ".*.part")); left != nil {
		t.Error(left)
	}
}

func TestDockersSizesAreReadAsDockerWritesThem(t *testing.T) {
	for text, want := range map[string]any{
		"4.035GB": int64(4_035_000_000), "4.857kB (0%)": int64(4_857), "0B": int64(0), "902.6MB": int64(902_600_000),
		"1.5GiB": int64(3 << 29), "12B": int64(12), "nothing": nil, " 2TB": int64(2_000_000_000_000), "3PB": int64(3_000_000_000_000_000),
	} {
		if got, err := dockerBytes(text); err != nil || got != want {
			t.Error(text, got, err)
		}
	}
	if _, err := dockerBytes("1.2.3GB"); err == nil || err.Error() != "could not convert string to float: '1.2.3'" {
		t.Error(err)
	}
}

func TestACommandIsNotWaitedForEver(t *testing.T) {
	_, err := run(context.Background(), []string{"sleep", "30"}, 100*time.Millisecond)
	if err == nil || err.Error() != "sleep 30 gave no answer within 0 s" {
		t.Error(err)
	}
}

func TestTheDatabaseIsAskedThroughDockerAsWataAndForReadsAlone(t *testing.T) {
	var asked [][]string
	collector := &Collector{Base: t.TempDir(), Docker: "docker", Command: func(_ context.Context, arguments []string) (string, error) {
		asked = append(asked, arguments)
		return "1\n", nil
	}}
	collector.Sample(context.Background())
	reads := 0
	for _, arguments := range asked {
		if arguments[len(arguments)-2] == "-c" {
			reads++
			if strings.Join(arguments[:8], " ") != "docker exec postgres psql -X -q -U wata" || !strings.HasPrefix(arguments[len(arguments)-1], "SELECT ") {
				t.Error(arguments)
			}
		}
	}
	if reads != 2 {
		t.Error(asked)
	}
}

// Each layer holds by itself: a name may become a link between the look and the opening.
func TestALinkIsNeitherOpenedNorTakenForAFile(t *testing.T) {
	place := t.TempDir()
	put(t, filepath.Join(place, "file"), "words")
	if err := os.Symlink(filepath.Join(place, "file"), filepath.Join(place, "link")); err != nil {
		t.Fatal(err)
	}
	held, err := enter(place)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if file, err := held.open("link", os.O_RDONLY, 0); err == nil {
		_ = file.Close()
		t.Error("opened through a link")
	}
	if mode, _, err := held.kind("link"); err != nil || mode&syscall.S_IFMT != syscall.S_IFLNK {
		t.Error("followed", mode, err)
	}
}

func TestTheWalkFollowsNoLinkAndADumpIsAPlainFile(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	put(t, filepath.Join(outside, "large"), strings.Repeat("x", 3<<20))
	put(t, filepath.Join(base, "var/lib/backups/wata-2026-11-15.dump"), "x")
	for name, aim := range map[string]string{
		"var/lib/folder": outside, "var/lib/file": filepath.Join(outside, "large"), "var/lib/backups/wata-2026-11-16.dump": filepath.Join(outside, "large"),
	} {
		if err := os.Symlink(aim, filepath.Join(base, name)); err != nil {
			t.Fatal(err)
		}
	}
	walked := folderSizes(base)
	if walked.sizes[""] >= 1<<20 {
		t.Error("counted what a link aims at", walked.sizes[""])
	}
	if _, entered := walked.sizes["var/lib/folder"]; entered {
		t.Error("entered a link")
	}
	dumps, err := (&Collector{Base: base}).dumps()
	if err != nil || len(dumps) != 1 {
		t.Error(dumps, err)
	}
}

func TestAPipeInTheWalksWayHoldsNobody(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan []string, 1)
	go func() { done <- namesIn(path) }()
	select {
	case names := <-done:
		if names != nil {
			t.Error("a pipe holds", names)
		}
	case <-time.After(10 * time.Second):
		t.Error("the walk waits for whoever writes to the pipe")
	}
}

func TestWhatTurnedIntoAPipeAfterTheLookIsNotRead(t *testing.T) {
	place := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(place, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := enter(place)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	done := make(chan bool, 1)
	go func() { _, found := held.readOpened("pipe"); done <- found }()
	select {
	case found := <-done:
		if found {
			t.Error("a pipe was read")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("held by a pipe")
	}
}
