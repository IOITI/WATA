// Package logging writes WATA's log files, line for line as the Python services write them.
//
// The files are read by others than people: the admin's Logs page and its AI agent, the health checks and the deploy
// look for exact lines in them. So a line keeps its form (2026-12-23 10:11:12,345 - INFO - src.trader - message), and
// a file its place, its size and its rotation. No secret reaches it: every line is cleaned first.
//
// The rest of the code logs through log/slog. A logger says its name with Named, the message is written whole, and
// attributes, which Python has not, come after it.
package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// nameKey is the attribute a logger keeps its name in.
const nameKey = "logger"

// Named is a logger of base that writes its lines under a name: src.trader for what was the Python package's.
func Named(base *slog.Logger, name string) *slog.Logger { return base.With(nameKey, name) }

// LevelCritical is Python's CRITICAL, over slog's levels.
const LevelCritical = slog.LevelError + 4

// Log is a service's log: its logger, and what its lines are cleaned of.
type Log struct {
	*slog.Logger
	Secrets *Secrets
	file    io.Closer
}

// Close closes the file.
func (l *Log) Close() error {
	if l.file == nil {
		return nil
	}
	return l.file.Close()
}

// configSecrets are the secrets the configuration may hold, no line of any service showing one.
var configSecrets = []string{
	"authentication.saxo.app_config_object.AppSecret",
	"webserver.app_secret",
	"telegram.bot_token",
	"rabbitmq.authentication.password",
}

// Open opens the log of an application, under the folder and at the level the configuration gives, and writes its
// first line.
func Open(c *config.Config, application string) (*Log, error) {
	path := filepath.Join(c.Text("logging.persistant.log_path", ""), application, application+".log")
	secrets := secretsOf(c)
	l, err := open(path, secrets, c.Text("logging.format", config.DefaultLogFormat), level(c.Text("logging.level", "INFO")))
	if err != nil {
		return nil, err
	}
	l.Info(fmt.Sprintf("-------------------------------- Started %s application", application))
	return l, nil
}

// secretsOf are those the configuration holds, which no line may say.
func secretsOf(c *config.Config) *Secrets {
	secrets := &Secrets{}
	for _, path := range configSecrets {
		secrets.Register(path, c.Text(path, ""))
	}
	password := passwordIn(c.Text("postgresql.dsn", ""))
	secrets.Register("postgresql.password", password)
	secrets.Register("postgresql.password, its escapes taken away", pytext.Unquote(password))
	return secrets
}

// OnStderr is the log of a program that writes no file: on stderr, which Docker keeps, from a level up.
func OnStderr(c *config.Config, least slog.Level) (*Log, error) {
	secrets := secretsOf(c)
	handler, err := newHandler(os.Stderr, secrets, c.Text("logging.format", config.DefaultLogFormat), least)
	if err != nil {
		return nil, err
	}
	return &Log{Logger: slog.New(handler), Secrets: secrets}, nil
}

// OpenAt opens the log of a program that reads no configuration: the file named, its lines as those of a configuration
// that says nothing of them.
func OpenAt(path string) (*Log, error) {
	return open(path, &Secrets{}, config.DefaultLogFormat, slog.LevelInfo)
}

func open(path string, secrets *Secrets, format string, least slog.Level) (*Log, error) {
	handler, err := newHandler(nil, secrets, format, least)
	if err != nil {
		return nil, err
	}
	out, err := openFile(path, largestFile, filesKept)
	if err != nil {
		return nil, fmt.Errorf("the log %s: %w", path, err)
	}
	handler.out = out
	return &Log{Logger: slog.New(handler), Secrets: secrets, file: out}, nil
}

// ForDocker is a log on stderr, which Docker keeps, and not in the file, which the console reads: Python's servers say
// there alone that a request could not be answered. Its lines are cleaned as the file's are.
func (l *Log) ForDocker() *slog.Logger {
	h, err := newHandler(os.Stderr, l.Secrets, config.DefaultLogFormat, slog.LevelInfo)
	if err != nil {
		panic(err) // the format is part of the program
	}
	return slog.New(h)
}

// Console is the log of a command that says what it does: every line from a level on, written where the command says it,
// each in the form given, and cleaned as the files' are.
func Console(out io.Writer, format string, least slog.Level) *Log {
	log := OnTerminal(out, format)
	log.Logger.Handler().(*handler).least = least
	return log
}

// OnTerminal is the log of a command run by hand: what is wrong alone, written where the command says it, each line in the
// form given. Its lines are cleaned as the files' are. The loggers of the names in silent say nothing, nor those under them.
func OnTerminal(out io.Writer, format string, silent ...string) *Log {
	secrets := &Secrets{}
	h, err := newHandler(out, secrets, format, slog.LevelWarn)
	if err != nil {
		panic(err) // the format is part of the program
	}
	h.silent = silent
	return &Log{Logger: slog.New(h), Secrets: secrets, file: io.NopCloser(nil)}
}

// Check says why Open would refuse a configuration that passed its own checks.
func Check(c *config.Config) error {
	_, err := partsOf(c.Text("logging.format", config.DefaultLogFormat))
	return err
}

// passwordIn is the password of an address, as it is written there. It is cut out as Python's urlsplit does it: Go's
// url.Parse refuses the whole address for a ^ in it, or a % that escapes nothing.
func passwordIn(address string) string {
	_, authority, _ := strings.Cut(address, "://")
	if end := strings.IndexAny(authority, "/?#"); end >= 0 {
		authority = authority[:end]
	}
	_, password, _ := strings.Cut(authority[:max(strings.LastIndex(authority, "@"), 0)], ":")
	return password
}

func level(name string) slog.Level {
	switch strings.ToUpper(name) {
	case "DEBUG":
		return slog.LevelDebug
	case "WARNING":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	case "CRITICAL":
		return LevelCritical
	}
	return slog.LevelInfo
}

func levelName(of slog.Level) string {
	switch {
	case of >= LevelCritical:
		return "CRITICAL"
	case of >= slog.LevelError:
		return "ERROR"
	case of >= slog.LevelWarn:
		return "WARNING"
	case of >= slog.LevelInfo:
		return "INFO"
	}
	return "DEBUG"
}

// handler writes a record as one line in the configuration's format.
type handler struct {
	out     io.Writer
	secrets *Secrets
	least   slog.Level
	line    []part
	name    string
	extra   string // the attributes given to the logger, as they are written
	group   string
	silent  []string // the names of the loggers that say nothing
	hushed  bool     // this is one of them, or under one
}

// part is a piece of a line: a field of the record, or the text between two of them.
type part struct {
	field string
	text  string
}

var fields = regexp.MustCompile(`%\((asctime|levelname|name|message)\)s|%%`)

// partsOf reads Python's format of a line. It knows the four fields that WATA's lines are read by, written whole, and
// refuses any other: %(lineno)d, %(levelname)-8s.
func partsOf(format string) ([]part, error) {
	var parts []part
	end := 0
	for _, at := range append(fields.FindAllStringSubmatchIndex(format, -1), []int{len(format), len(format), -1, -1}) {
		between := format[end:at[0]]
		if i := strings.Index(between, "%"); i >= 0 {
			return nil, fmt.Errorf("logging.format: WATA in Go writes %%(asctime)s, %%(levelname)s, %%(name)s and %%(message)s alone, and not %s",
				pytext.Head(strings.TrimSpace(between[i:]), 20))
		}
		parts = append(parts, part{text: between})
		end = at[1]
		switch {
		case at[2] >= 0:
			parts = append(parts, part{field: format[at[2]:at[3]]})
		case at[0] < at[1]:
			parts = append(parts, part{text: "%"})
		}
	}
	return parts, nil
}

func newHandler(out io.Writer, secrets *Secrets, format string, least slog.Level) (*handler, error) {
	parts, err := partsOf(format)
	return &handler{out: out, secrets: secrets, least: least, name: "root", line: parts}, err
}

func (h *handler) Enabled(_ context.Context, of slog.Level) bool { return of >= h.least && !h.hushed }

func (h *handler) WithAttrs(attributes []slog.Attr) slog.Handler {
	with := *h
	for _, one := range attributes {
		if one.Key == nameKey && h.group == "" {
			with.name = one.Value.String()
			with.hushed = slices.ContainsFunc(h.silent, func(name string) bool { return with.name == name || strings.HasPrefix(with.name, name+".") })
		} else {
			with.extra += written(h.group, one)
		}
	}
	return &with
}

func (h *handler) WithGroup(name string) slog.Handler {
	with := *h
	with.group += name + "."
	return &with
}

func written(group string, a slog.Attr) string { return fmt.Sprintf(" %s%s=%v", group, a.Key, a.Value) }

func (h *handler) Handle(_ context.Context, record slog.Record) error {
	message := record.Message + h.extra
	record.Attrs(func(a slog.Attr) bool {
		message += written(h.group, a)
		return true
	})
	message = h.secrets.Redact(message)
	line := make([]byte, 0, len(message)+80)
	for _, p := range h.line {
		switch p.field {
		case "asctime":
			line = appendMoment(line, record.Time)
		case "levelname":
			line = append(line, levelName(record.Level)...)
		case "name":
			line = append(line, h.name...)
		case "message":
			line = append(line, message...)
		default:
			line = append(line, p.text...)
		}
	}
	_, err := h.out.Write(append(line, '\n'))
	if err != nil {
		// Where Python says it too, and Docker keeps it: slog drops what is returned here.
		fmt.Fprintf(os.Stderr, "The log could not be written as it should (%s): %s\n", strings.ReplaceAll(err.Error(), "\n", "; "), line)
	}
	return err
}

// appendMoment writes 2026-12-23 10:11:12,345: the server's clock, the milliseconds cut and not rounded.
func appendMoment(line []byte, t time.Time) []byte {
	if t.IsZero() {
		t = pytime.Now()
	}
	line = t.Local().AppendFormat(line, "2006-01-02 15:04:05")
	return fmt.Appendf(line, ",%03d", t.Nanosecond()/1e6)
}
