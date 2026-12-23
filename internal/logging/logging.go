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
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/config"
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
func (l *Log) Close() error { return l.file.Close() }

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
	out, err := openFile(path, largestFile, filesKept)
	if err != nil {
		return nil, fmt.Errorf("the log %s: %w", path, err)
	}
	secrets := &Secrets{}
	for _, path := range configSecrets {
		secrets.Register(path, c.Text(path, ""))
	}
	if dsn, err := url.Parse(c.Text("postgresql.dsn", "")); err == nil && dsn.User != nil {
		password, _ := dsn.User.Password()
		secrets.Register("postgresql.password", password)
	}
	handler, err := newHandler(out, secrets, c.Text("logging.format", config.DefaultLogFormat), level(c.Text("logging.level", "INFO")))
	if err != nil {
		return nil, err
	}
	l := &Log{Logger: slog.New(handler), Secrets: secrets, file: out}
	l.Info(fmt.Sprintf("-------------------------------- Started %s application", application))
	return l, nil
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
}

// part is a piece of a line: a field of the record, or the text between two of them.
type part struct {
	field string
	text  string
}

var fields = regexp.MustCompile(`%\((\w+)\)s|%%`)

// newHandler reads Python's format of a line, of which it knows the four fields WATA's holds.
func newHandler(out io.Writer, secrets *Secrets, format string, least slog.Level) (*handler, error) {
	h := &handler{out: out, secrets: secrets, least: least, name: "root"}
	end := 0
	for _, at := range fields.FindAllStringSubmatchIndex(format, -1) {
		h.line = append(h.line, part{text: format[end:at[0]]})
		end = at[1]
		if at[2] < 0 {
			h.line = append(h.line, part{text: "%"})
			continue
		}
		switch field := format[at[2]:at[3]]; field {
		case "asctime", "levelname", "name", "message":
			h.line = append(h.line, part{field: field})
		default:
			return nil, fmt.Errorf("logging.format: %%(%s)s is not a field WATA writes (asctime, levelname, name, message)", field)
		}
	}
	h.line = append(h.line, part{text: format[end:]})
	return h, nil
}

func (h *handler) Enabled(_ context.Context, of slog.Level) bool { return of >= h.least }

func (h *handler) WithAttrs(attributes []slog.Attr) slog.Handler {
	with := *h
	for _, one := range attributes {
		if one.Key == nameKey && h.group == "" {
			with.name = one.Value.String()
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
