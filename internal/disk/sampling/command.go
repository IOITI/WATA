package sampling

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/program/argparse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// Summary is a sample in a few lines: the disk, each family, what failed.
func Summary(latest *pyjson.Object) string {
	var lines []string
	if holding := disk.HoldingWATA(latest); holding.Len() > 0 {
		total, _ := pyjson.Real(holding.Get("total"))
		available, _ := pyjson.Real(holding.Get("available"))
		lines = append(lines, fmt.Sprintf("%s  %s: %s GB free of %s GB (%s %%), measured in %s s",
			pytext.Str(latest.Get("at")), pytext.Str(holding.Get("mount")), pynum.Fixed(available/1e9, 1), pynum.Fixed(total/1e9, 1),
			pynum.Fixed(available/total*100, 1), pytext.Str(latest.Get("took_seconds"))))
	}
	trend := latest.In("trend")
	if pace, is := pyjson.Real(trend.Get("available_per_day")); is {
		lines = append(lines, fmt.Sprintf("Free space: %s MB a day over %s days", pynum.Signed(pace/1e6, 1), pytext.Str(trend.Get("over_days"))))
	}
	sizes := disk.Sizes(latest)
	totals := disk.FamilySizes(sizes)
	for _, family := range disk.Families {
		lines = append(lines, fmt.Sprintf("  %s %8s GB", padded(family, 24), pynum.Fixed(float64(totals[family])/1e9, 2)))
		for _, kind := range disk.Kinds {
			if kind.Family == family && sizes[kind.ID] != 0 {
				lines = append(lines, fmt.Sprintf("    %s %10s MB", padded(kind.Label, 30), pynum.Fixed(float64(sizes[kind.ID])/1e6, 1)))
			}
		}
	}
	for source, failed := range latest.In("errors").All() {
		lines = append(lines, fmt.Sprintf("Not measured: %s: %s", source, pytext.Str(failed)))
	}
	return strings.Join(lines, "\n")
}

func padded(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-utf8.RuneCountInString(text)))
}

const usage = "usage: watadisk [-h] [--base BASE] {now,show}\n"

const help = usage + `
watadisk: an hourly sample of the server's disk and what WATA takes of it.

positional arguments:
  {now,show}

options:
  -h, --help   show this help message and exit
  --base BASE  WATA's folder on the server (/app/wata)
`

// arguments reads the command line as argparse does.
func arguments(given []string) (command, base string, asked bool, err error) {
	base = Base
	var unknown []string
	for i := 0; i < len(given); i++ {
		one := given[i]
		option, value, joined := strings.Cut(one, "=")
		switch {
		case one == "-h" || len(one) > 2 && strings.HasPrefix("--help", one):
			return "", "", true, nil
		case len(option) > 2 && strings.HasPrefix("--base", option):
			if !joined {
				if i+1 == len(given) || strings.HasPrefix(given[i+1], "-") && len(given[i+1]) > 1 {
					return "", "", false, errors.New("argument --base: expected one argument")
				}
				i++
				value = given[i]
			}
			base = value
		case strings.HasPrefix(one, "-") && len(one) > 1:
			unknown = append(unknown, one)
		case command == "":
			if one != "now" && one != "show" {
				return "", "", false, errors.New(argparse.WrongChoice("command", one, "now", "show"))
			}
			command = one
		default:
			unknown = append(unknown, one)
		}
	}
	if command == "" {
		return "", "", false, errors.New("the following arguments are required: command")
	}
	if len(unknown) > 0 {
		return "", "", false, errors.New("unrecognized arguments: " + strings.Join(unknown, " "))
	}
	return command, base, false, nil
}

// Command is watadisk: "now" takes a sample, keeps it and says it, "show" says the newest one. It returns the exit code.
func Command(ctx context.Context, given []string, out, problems io.Writer) int {
	command, base, asked, err := arguments(given)
	switch {
	case asked:
		_, _ = io.WriteString(out, help)
		return 0
	case err != nil:
		_, _ = fmt.Fprintf(problems, "%swatadisk: error: %s\n", usage, err)
		return 2
	}
	unix.Umask(0o022)
	own, readers := filepath.Join(base, OwnFolder), filepath.Join(base, Folder)
	if command == "show" {
		latest := newest(own, readers)
		if latest == nil {
			_, _ = fmt.Fprintf(problems, "No sample to show in %s\n", own)
			return 1
		}
		_, _ = fmt.Fprintln(out, Summary(latest))
		return 0
	}
	failed := func(err error) int {
		_, _ = fmt.Fprintf(problems, "watadisk: %s\n", pytext.OSError(err))
		return 1
	}
	held, err := openFolder(own, 0o700)
	if err != nil {
		return failed(err)
	}
	lock, err := held.open(lockFile, unix.O_RDWR|unix.O_CREAT, 0o644)
	held.Close()
	if err != nil {
		return failed(err)
	}
	defer func() { _ = lock.Close() }()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_, _ = fmt.Fprintln(problems, "A sample is being taken already")
		return 0
	}
	docker, set := os.LookupEnv("WATA_DOCKER")
	if !set {
		docker = "docker"
	}
	collector := &Collector{Base: base, Docker: docker}
	sample := collector.Sample(ctx)
	if ctx.Err() != nil {
		return 128 + int(syscall.SIGTERM) // told to stop: a sample cut short is not kept
	}
	latest, err := Keep(own, sample, readers)
	if err != nil {
		return failed(err)
	}
	if err := Publish(own, readers); err != nil {
		_, _ = fmt.Fprintln(out, Summary(latest))
		_, _ = fmt.Fprintf(problems, "Kept in %s, not copied to %s: %s\n", own, readers, pytext.OSError(err))
		return 1
	}
	_, _ = fmt.Fprintln(out, Summary(latest))
	return 0
}
