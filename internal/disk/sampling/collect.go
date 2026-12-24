// Package sampling is the server's hourly sample of its disk: it measures what WATA takes of it, keeps the samples of the
// last 14 days, and copies them where the other services read them. It runs on the host, as root.
//
// A sample holds the filesystems (statvfs), the folders under WATA's (by the blocks their files take, links not followed,
// other disks not entered), each release's folder, the day files' first and last day, the dumps, Docker's usage, the
// system's logs and the containers' own, and the database's tables with their partitions. A source that fails is said in
// the sample's errors and the rest measured.
package sampling

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Base is WATA's folder on the server.
const Base = "/app/wata"

const (
	version           = 1
	databaseContainer = "postgres"
	commandTime       = 60 * time.Second
	logFolder         = "var/log"
)

// named are the folders whose size a sample always holds, 0 when absent: the kinds read them.
var named = []string{
	"", "var/lib/postgresql", logFolder, "var/lib/backups", "var/lib/admin", "var/lib/admin/ta", "var/lib/admin/agent",
	"var/lib/backtests", "var/lib/backtests/runs", "var/lib/backtests/_signal_cache", "var/lib/price_history",
	"var/lib/price_history/dukascopy", "var/lib/price_history/dukascopy/bars", "var/lib/price_history/dukascopy/raw",
	"var/lib/price_history/capital", "var/lib/price_history/capital/bars", "var/lib/price_history/capital/quotes",
	"var/lib/price_history/research", "var/lib/price_export", "var/lib/rabbitmq", "release",
}

// Other folders down to this depth are kept when they take this much.
const (
	recordedDepth = 3
	recordedLeast = 1024 * 1024
)

// dayFiles are the folders of a file per day, <root>/<label>/<YYYY-MM-DD>.csv.gz.
var dayFiles = []struct{ kind, folder string }{
	{"dukascopy", "var/lib/price_history/dukascopy/bars"},
	{"capital_day_files", "var/lib/price_history/capital/bars"},
}

// A name may end with a line feed, which Python's $ passes over.
var (
	dayFile       = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\.csv\.gz$`)
	dumpFile      = regexp.MustCompile(`^wata-(\d{4}-\d{2}-\d{2})(-full)?\.dump$`)
	versionFolder = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	dockerSize    = regexp.MustCompile(`^[\s\x1c-\x1f\x{85}\p{Z}]*([\d.]+)[\s\x1c-\x1f\x{85}\p{Z}]*([kKmMgGtTpP]i?)?B`)
	cacheSaid     = regexp.MustCompile(`^(Shared|Total):\s*(\S+)\s*$`)
)

const tablesSQL = "SELECT coalesce(parent.relname, c.relname), c.relname, pg_total_relation_size(c.oid) " +
	"FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace " +
	"LEFT JOIN pg_inherits i ON i.inhrelid = c.oid LEFT JOIN pg_class parent ON parent.oid = i.inhparent " +
	"WHERE n.nspname = 'public' AND c.relkind = 'r'"

const databaseSQL = "SELECT pg_database_size(current_database())"

var units = map[string]float64{
	"": 1, "k": 1e3, "m": 1e6, "g": 1e9, "t": 1e12, "p": 1e15,
	"ki": 1 << 10, "mi": 1 << 20, "gi": 1 << 30, "ti": 1 << 40, "pi": 1 << 50,
}

// dockerBytes reads a size as Docker writes it (4.035GB, 4.857kB (0%), 0B): decimal units, binary ones read too. It gives
// nil for what is none, and an error for figures that are no number.
func dockerBytes(text string) (any, error) {
	found := dockerSize.FindStringSubmatch(text)
	if found == nil {
		return nil, nil
	}
	factor, known := units[strings.ToLower(found[2])]
	if !known {
		return nil, nil
	}
	n, err := strconv.ParseFloat(found[1], 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return nil, fmt.Errorf("could not convert string to float: %s", pytext.Repr(found[1]))
	}
	return int64(n * factor), nil
}

// buildCacheShared is what docker buildx du says the build cache shares with the images, and its total. Its summary ends
// Shared:, Private:, Reclaimable:, Total:; with nothing shared it has no Shared: line.
func buildCacheShared(text string) (shared, total any, err error) {
	said := map[string]any{}
	for _, line := range pytext.SplitLines(text) {
		if found := cacheSaid.FindStringSubmatch(pytext.Strip(line)); found != nil {
			if said[found[1]], err = dockerBytes(found[2]); err != nil {
				return nil, nil, err
			}
		}
	}
	if total = said["Total"]; total == nil {
		return nil, nil, nil
	}
	if shared, known := said["Shared"]; known {
		return shared, total, nil
	}
	return int64(0), total, nil
}

// Collector measures a server.
type Collector struct {
	Base   string // WATA's folder
	Docker string // the command

	// Command runs one and gives what it wrote; Run when not set.
	Command func(ctx context.Context, arguments []string) (string, error)
}

// Run is a command's output; its error says its last words when it fails.
func Run(ctx context.Context, arguments []string) (string, error) {
	return run(ctx, arguments, commandTime)
}

func run(ctx context.Context, arguments []string, timeout time.Duration) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(bounded, arguments[0], arguments[1:]...) //nolint:gosec // docker, as the server names it
	var out, said bytes.Buffer
	command.Stdout, command.Stderr = &out, &said
	command.WaitDelay = time.Second
	err := command.Run()
	first := strings.Join(arguments[:min(3, len(arguments))], " ")
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("%s is not installed", arguments[0])
	case errors.Is(bounded.Err(), context.DeadlineExceeded):
		return "", fmt.Errorf("%s gave no answer within %s s", first, pynum.Fixed(timeout.Seconds(), 0))
	case errors.As(err, &exit):
		words := said.String()
		if words == "" {
			words = out.String()
		}
		lines := pytext.SplitLines(pytext.Strip(pytext.Decode([]byte(words))))
		if len(lines) > 0 {
			return "", fmt.Errorf("%s failed: %s", first, lines[len(lines)-1])
		}
		status := exit.ExitCode()
		if signal, is := exit.Sys().(syscall.WaitStatus); is && signal.Signaled() {
			status = -int(signal.Signal())
		}
		return "", fmt.Errorf("%s failed: %d", first, status)
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		return "", errors.New(pytext.OSError(err))
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(pytext.Decode(out.Bytes())), nil
}

func (c *Collector) command(ctx context.Context, arguments ...string) (string, error) {
	if c.Command != nil {
		return c.Command(ctx, arguments)
	}
	return Run(ctx, arguments)
}

// Sample measures the server.
func (c *Collector) Sample(ctx context.Context) *pyjson.Object {
	failed := &pyjson.Object{}
	// Each source alone: what fails is said, the rest measured.
	source := func(name string, err error) bool {
		if err != nil {
			failed.Set(name, pytext.Head(pytext.OSError(err), 300))
		}
		return err == nil
	}
	started := time.Now()
	at := pytime.Now()
	root, err := c.dockerRoot(ctx)
	source("docker_root", err)
	found := pyjson.Obj("v", version, "at", pytime.ISO(at), "base", c.Base)

	systems, err := c.filesystems(root)
	if !source("filesystems", err) {
		systems = []any{}
	}
	found.Set("filesystems", systems)

	walked := folderSizes(c.Base)
	found.Set("folders", keptFolders(walked))
	var releases any
	if len(walked.order) > 0 {
		versions := &pyjson.Object{}
		for _, name := range walked.order {
			if !strings.Contains(name, "/") && versionFolder.MatchString(name) {
				versions.Set(name, walked.sizes[name])
			}
		}
		releases = versions
	}
	found.Set("releases", releases)

	host := &pyjson.Object{}
	places := []struct{ name, path string }{
		{"/var/log", "/var/log"},
		{"/var/lib/docker/containers", filepath.Join(orDocker(root), "containers")},
	}
	for _, place := range places {
		if isDir(place.path) {
			host.Set(place.name, folderSizes(place.path).sizes[""])
		}
	}
	found.Set("host_folders", host)

	dumps, err := c.dumps()
	if !source("dumps", err) {
		dumps = []any{}
	}
	found.Set("dumps", dumps)

	held, err := c.dayFiles()
	if !source("day_files", err) {
		held = &pyjson.Object{}
	}
	found.Set("day_files", held)

	usage, err := c.dockerDF(ctx)
	if source("docker", err) {
		found.Set("docker", usage)
	} else {
		found.Set("docker", nil)
	}

	tables, partitions, size, err := c.tables(ctx)
	if source("database", err) {
		found.Set("tables", tables).Set("partitions", partitions).Set("database_bytes", size)
	}
	found.Set("took_seconds", pynum.Round(time.Since(started).Seconds(), 2))
	return found.Set("errors", failed)
}

func orDocker(root string) string {
	if root == "" {
		return "/var/lib/docker"
	}
	return root
}

func isDir(path string) bool {
	found, err := os.Stat(path)
	return err == nil && found.IsDir()
}

func (c *Collector) dockerRoot(ctx context.Context) (string, error) {
	out, err := c.command(ctx, c.Docker, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		return "", err
	}
	return orDocker(pytext.Strip(out)), nil
}

func (c *Collector) filesystems(root string) ([]any, error) {
	mounts := mountPoints()
	byDevice := map[uint64]*pyjson.Object{}
	systems := []any{}
	for _, path := range []string{c.Base, root, "/"} {
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		device := deviceOf(info)
		if held, known := byDevice[device]; known {
			held.Set("paths", append(held.List("paths"), path))
			continue
		}
		space, err := spaceOf(path)
		if err != nil {
			return nil, &fs.PathError{Op: "statvfs", Path: path, Err: err}
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			resolved = path
		}
		if resolved, err = filepath.Abs(resolved); err != nil {
			return nil, err
		}
		system := pyjson.Obj(
			"mount", mountOf(resolved, mounts), "paths", []any{path},
			"total", space.blocks*space.size, "used", (space.blocks-space.free)*space.size,
			"free", space.free*space.size, "available", space.available*space.size,
			"inodes_total", space.files, "inodes_free", space.filesFree,
		)
		byDevice[device] = system
		systems = append(systems, system)
	}
	for _, one := range systems {
		system, _ := one.(*pyjson.Object)
		system.Set("wata", slices.Contains(system.List("paths"), any(c.Base)))
	}
	return systems, nil
}

// sizes are the bytes of folders, in the order the walk met them.
type sizes struct {
	order []string
	sizes map[string]int64
}

func (s *sizes) add(name string, n int64) {
	if _, known := s.sizes[name]; !known {
		s.order = append(s.order, name)
	}
	s.sizes[name] += n
}

func deviceOf(info fs.FileInfo) uint64 {
	status, _ := info.Sys().(*syscall.Stat_t)
	return uint64(status.Dev) //nolint:unconvert,gosec // its type differs from a system to another
}

// folderSizes is every folder under root (relative, "" for itself) with the bytes its files and folders take on the disk,
// links not followed and other disks not entered.
func folderSizes(root string) sizes {
	totals := sizes{sizes: map[string]int64{}}
	info, err := os.Stat(root)
	if err != nil {
		return totals
	}
	device := deviceOf(info)
	var own []string
	owned := map[string]int64{}
	stack := []string{""}
	for len(stack) > 0 {
		relative := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		folder := root
		if relative != "" {
			folder = filepath.Join(root, relative)
		}
		size := int64(0)
		for _, name := range namesIn(folder) {
			status, err := os.Lstat(filepath.Join(folder, name))
			if err != nil || deviceOf(status) != device {
				continue
			}
			size += blocksOf(status)
			if status.IsDir() {
				below := name
				if relative != "" {
					below = relative + "/" + name
				}
				stack = append(stack, below)
			}
		}
		own = append(own, relative)
		owned[relative] = size
	}
	for _, relative := range own {
		var parts []string
		if relative != "" {
			parts = strings.Split(relative, "/")
		}
		for depth := range len(parts) + 1 {
			totals.add(strings.Join(parts[:depth], "/"), owned[relative])
		}
	}
	return totals
}

// namesIn are the entries of a folder, in the order the system gives them; what could be read of a folder that fails.
func namesIn(folder string) []string {
	// As a folder alone: a container that puts a pipe in its place would hold this run for good.
	opened, err := os.OpenFile(folder, os.O_RDONLY|syscall.O_DIRECTORY, 0) //nolint:gosec // a folder of the walk
	if err != nil {
		return nil
	}
	defer func() { _ = opened.Close() }()
	names, _ := opened.Readdirnames(-1)
	return names
}

func blocksOf(info fs.FileInfo) int64 {
	status, _ := info.Sys().(*syscall.Stat_t)
	return status.Blocks * 512
}

func keptFolders(walked sizes) *pyjson.Object {
	kept := &pyjson.Object{}
	if len(walked.order) == 0 {
		return kept
	}
	for _, path := range named {
		kept.Set(path, walked.sizes[path])
	}
	for _, path := range walked.order {
		depth := 0
		if path != "" {
			depth = strings.Count(path, "/") + 1
		}
		top, _, _ := strings.Cut(path, "/")
		switch size := walked.sizes[path]; {
		case strings.HasPrefix(path, logFolder+"/") && depth == 3:
			kept.Set(path, size)
		// A release's folders are said in releases, each whole.
		case depth <= recordedDepth && size >= recordedLeast && !versionFolder.MatchString(top):
			kept.Set(path, size)
		}
	}
	return kept
}

func (c *Collector) dumps() ([]any, error) {
	folder := filepath.Join(c.Base, "var/lib/backups")
	found := []any{}
	if !isDir(folder) {
		return found, nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries { // sorted by name
		match := dumpFile.FindStringSubmatch(entry.Name())
		if match == nil || !entry.Type().IsRegular() {
			continue
		}
		info, err := os.Lstat(filepath.Join(folder, entry.Name()))
		if err != nil {
			return nil, err
		}
		found = append(found, pyjson.Obj("file", entry.Name(), "day", match[1], "full", match[2] != "", "bytes", blocksOf(info)))
	}
	return found, nil
}

func (c *Collector) dayFiles() (*pyjson.Object, error) {
	found := &pyjson.Object{}
	for _, held := range dayFiles {
		root := filepath.Join(c.Base, held.folder)
		if !isDir(root) {
			continue
		}
		labels, err := os.ReadDir(root) // sorted by name
		if err != nil {
			return nil, err
		}
		var days []string
		perLabel := &pyjson.Object{}
		for _, label := range labels {
			folder := filepath.Join(root, label.Name())
			if !isDir(folder) {
				continue
			}
			entries, err := os.ReadDir(folder)
			if err != nil {
				return nil, err
			}
			var its []string
			for _, entry := range entries {
				if match := dayFile.FindStringSubmatch(entry.Name()); match != nil {
					its = append(its, match[1])
				}
			}
			if len(its) == 0 {
				continue
			}
			slices.Sort(its)
			perLabel.Set(label.Name(), pyjson.Obj("days", len(its), "first", its[0], "last", its[len(its)-1]))
			days = append(days, its...)
		}
		if len(days) > 0 {
			found.Set(held.kind, pyjson.Obj("days", len(days), "first", slices.Min(days), "last", slices.Max(days), "labels", perLabel))
		}
	}
	return found, nil
}

var dockerNames = map[string]string{"Images": "images", "Containers": "containers", "Local Volumes": "volumes", "Build Cache": "build_cache"}

func (c *Collector) dockerDF(ctx context.Context) (*pyjson.Object, error) {
	out, err := c.command(ctx, c.Docker, "system", "df", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	reclaimable := &pyjson.Object{}
	found := pyjson.Obj("reclaimable", reclaimable)
	for _, line := range pytext.SplitLines(out) {
		if pytext.Strip(line) == "" {
			continue
		}
		value, err := pyjson.UnmarshalString(line)
		if err != nil {
			return nil, err
		}
		row, is := value.(*pyjson.Object)
		if !is {
			return nil, fmt.Errorf("'%s' object has no attribute 'get'", pyjson.TypeName(value))
		}
		kind, is := row.Get("Type").(string)
		name, known := dockerNames[kind]
		if !is || !known {
			continue
		}
		for _, figure := range []struct {
			key string
			in  *pyjson.Object
		}{{"Size", found}, {"Reclaimable", reclaimable}} {
			text := ""
			if row.Has(figure.key) {
				text = pytext.Str(row.Get(figure.key))
			}
			n, err := dockerBytes(text)
			if err != nil {
				return nil, err
			}
			figure.in.Set(name, n)
		}
	}
	// Docker's build cache counts the layers it shares with the images, which the images count already: the cache is what no
	// image holds. Its total stays beside it; buildx not answering, the total as before.
	du, err := c.command(ctx, c.Docker, "buildx", "du")
	if err != nil {
		return found, nil //nolint:nilerr // the total as before
	}
	shared, total, err := buildCacheShared(du)
	if err != nil || shared == nil || total == nil || found.Get("build_cache") == nil {
		return found, nil //nolint:nilerr // the total as before
	}
	all, _ := total.(int64)
	part, _ := shared.(int64)
	found.Set("build_cache_total", found.Get("build_cache"))
	found.Set("build_cache_shared", part)
	return found.Set("build_cache", max(0, all-part)), nil
}

func (c *Collector) psql(ctx context.Context, sql string) (string, error) {
	return c.command(ctx, c.Docker, "exec", databaseContainer, "psql", "-X", "-q", "-U", "wata", "-d", "wata",
		"-tA", "-F", "\t", "-v", "ON_ERROR_STOP=1", "-c", sql)
}

func digits(text string) (int64, bool) {
	if text == "" || strings.Trim(text, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil
}

func (c *Collector) tables(ctx context.Context) (tables, partitions *pyjson.Object, size int64, err error) {
	out, err := c.psql(ctx, tablesSQL)
	if err != nil {
		return nil, nil, 0, err
	}
	tables, partitions = &pyjson.Object{}, &pyjson.Object{}
	total := int64(0)
	for _, line := range pytext.SplitLines(out) {
		parts := strings.Split(line, "\t")
		if len(parts) != 3 {
			continue
		}
		n, is := digits(pytext.Strip(parts[2]))
		if !is {
			continue
		}
		parent, name := parts[0], parts[1]
		held, _ := tables.Get(parent).(int64)
		tables.Set(parent, held+n)
		total += n
		if _, month := disk.PartitionMonth(name); month && parent != name {
			months := partitions.In(parent)
			if months == nil {
				months = &pyjson.Object{}
				partitions.Set(parent, months)
			}
			months.Set(name, n)
		}
	}
	database, err := c.psql(ctx, databaseSQL)
	if err != nil {
		return nil, nil, 0, err
	}
	if n, is := digits(pytext.Strip(database)); is {
		total = n
	}
	return tables, partitions, total, nil
}

func mountPoints() []string {
	content, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return []string{"/"}
	}
	var mounts []string
	for _, line := range strings.Split(string(content), "\n") {
		if fields := pytext.Fields(line); len(fields) > 1 {
			mounts = append(mounts, fields[1])
		}
	}
	return mounts
}

func mountOf(path string, mounts []string) string {
	best := "/"
	for _, mount := range mounts {
		if (path == mount || strings.HasPrefix(path, strings.TrimRight(mount, "/")+"/")) && len(mount) > len(best) {
			best = mount
		}
	}
	return best
}
