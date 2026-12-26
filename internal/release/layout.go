package release

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/IOITI/wata/internal/pytext"
)

// layout is where everything is on the server.
type layout struct {
	base     string // /app/wata
	packages string // where a deploy leaves the packages it unpacked
	lease    string // where the agent of a cluster says whether this server leads
}

func (l layout) own(names ...string) string {
	return filepath.Join(l.base, "release", filepath.Join(names...))
}

func (l layout) pins() string      { return l.own("images.env") }
func (l layout) history() string   { return l.own("history.jsonl") }
func (l layout) lock() string      { return l.own(".lock") }
func (l layout) status() string    { return l.own("status", "status.json") }
func (l layout) requests() string  { return l.own("requests") }
func (l layout) manifests() string { return l.own("manifests") }

func (l layout) env() string    { return filepath.Join(l.base, ".env") }
func (l layout) config() string { return filepath.Join(l.base, "etc", "config.json") }

// compose is the folder of a release's compose files.
func (l layout) compose(version string) string { return filepath.Join(l.base, version, "deploy") }

// onHost is, on the server, a path that a container has its files at.
func (l layout) onHost(path string) string {
	if inside, is := strings.CutPrefix(path, "/app/"); is {
		return filepath.Join(l.base, inside)
	}
	return path
}

// newest is the newest release installed: the one whose compose files every command uses.
func (l layout) newest() (string, error) {
	path := filepath.Join(l.base, "VERSION")
	text, err := os.ReadFile(path)
	if err != nil {
		return "", refusef("No release is installed (%s: %s)", path, reason(err))
	}
	version := pytext.Strip(pytext.Decode(text))
	if !isRelease(version) {
		return "", refusef("%s does not name a release: %s", path, pytext.Repr(version))
	}
	return version, nil
}

// installed are the releases whose folder is on the server, the newest first.
func (l layout) installed() ([]string, error) {
	entries, err := os.ReadDir(l.base)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, entry := range entries {
		if isRelease(entry.Name()) && isFile(filepath.Join(l.compose(entry.Name()), "docker-compose.yml")) {
			found = append(found, entry.Name())
		}
	}
	slices.SortStableFunc(found, func(a, b string) int { return slices.Compare(numbers(b), numbers(a)) })
	return found, nil
}

func isFile(path string) bool {
	about, err := os.Stat(path)
	return err == nil && about.Mode().IsRegular()
}

var releaseNumber = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func isRelease(name string) bool { return releaseNumber.MatchString(name) }

// numbers are those of a release, which 0.9.0 comes before 0.10.0 by.
func numbers(version string) []int {
	var numbers []int
	for part := range strings.SplitSeq(version, ".") {
		n, _ := strconv.Atoi(part)
		numbers = append(numbers, n)
	}
	return numbers
}

const (
	ours        = "wata-base"
	backupsOurs = "wata-backup"
)

// imageFor is the image a release has for a container.
func imageFor(container, version string) string {
	if container == backups {
		return backupsOurs + ":" + version
	}
	return ours + ":" + version
}

// versionOf is the release that an image's name says, the one of a second image of it too (wata-base:0.61.0-5f1c2d3e4a5b).
// It is "" for any other.
func versionOf(image string) string {
	at := strings.LastIndexByte(image, ':')
	if at < 0 {
		return ""
	}
	version, _, _ := strings.Cut(image[at+1:], "-")
	if !isRelease(version) {
		return ""
	}
	return version
}

// reason is the system's word for what it refused, without the file it is about.
func reason(err error) string {
	number := syscall.Errno(0)
	if !asErrno(err, &number) {
		return err.Error()
	}
	words := number.Error()
	return strings.ToUpper(words[:1]) + words[1:]
}

// write puts a text in a file of the deploy's own in place of what it held, on the disk before it takes its place: a server
// that stops in between is left with the one or the other.
func write(path string, text []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // read by the console beside
		return err
	}
	partial := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	file, err := os.OpenFile(partial, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644) //nolint:gosec // the same
	if err != nil {
		return err
	}
	_, err = file.Write(text)
	if err == nil {
		err = file.Chmod(0o644)
	}
	if err == nil {
		err = file.Sync()
	}
	if closed := file.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	return os.Rename(partial, path)
}
