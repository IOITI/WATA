// Package config reads WATA's config.json and refuses the one the services could not run on.
//
// The file is read by its keys, a dotted path at a time, and each package makes its own settings of the section it
// needs. What a value is written as matters and is kept: 7 is not 7.0, and an absent key is not a null one.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync/atomic"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// DefaultLogFormat is the format of a log line when logging.format gives none.
const DefaultLogFormat = "%(asctime)s - %(levelname)s - %(name)s - %(message)s"

// Config is a configuration that passed every check. It may be read by several goroutines while another lays a value in
// it. What it gives is not to be changed.
type Config struct {
	data atomic.Pointer[pyjson.Object]
	// Path is where it was read, "" for one that was given.
	Path string
	// Warnings are what the checks found worth saying, and no reason to refuse.
	Warnings []string
}

// Load reads and checks the file at path.
func Load(path string) (*Config, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("Config file not found: %s", path)
	}
	if err != nil {
		return nil, err
	}
	c, err := Parse(content)
	if err != nil {
		return nil, err
	}
	c.Path = path
	return c, nil
}

// Parse reads and checks the content of a configuration file.
func Parse(content []byte) (*Config, error) {
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, err
	}
	data, is := value.(*pyjson.Object)
	if !is {
		return nil, noAttribute(value, "get")
	}
	return New(data)
}

// New checks a configuration already read. It fills in the defaults the services count on (logging.format, the trading
// timezone), in data itself.
func New(data *pyjson.Object) (*Config, error) {
	c := &Config{}
	c.data.Store(data)
	if err := c.check(); err != nil {
		return nil, err
	}
	return c, nil
}

// noAttribute is Python's refusal of a value that is not of the kind the code takes it for: a text where an object is
// expected. The configuration is then as wrong as any other, in words of its own.
func noAttribute(value any, name string) error {
	return &Crash{"AttributeError", fmt.Sprintf("'%s' object has no attribute '%s'", pyjson.TypeName(value), name)}
}

// lookup gives what is at a dotted path, nil when there is nothing, or fails on a step that is no object.
func (c *Config) lookup(path string) (any, error) {
	var value any = c.data.Load()
	for key := range strings.SplitSeq(path, ".") {
		object, is := value.(*pyjson.Object)
		if !is {
			return nil, noAttribute(value, "get")
		}
		if value = object.Get(key); value == nil {
			return nil, nil
		}
	}
	return value, nil
}

// Value is what the configuration holds at a dotted path, trade.config.general.timezone for one. nil when there is
// nothing there, or null.
func (c *Config) Value(path string) any {
	value, _ := c.lookup(path)
	return value
}

// Holds says whether something is written at a path, null too.
func (c *Config) Holds(path string) bool {
	var value any = c.data.Load()
	for key := range strings.SplitSeq(path, ".") {
		object, is := value.(*pyjson.Object)
		if !is || !object.Has(key) {
			return false
		}
		value = object.Get(key)
	}
	return true
}

// Section is the object at a path, an empty one when there is none.
func (c *Config) Section(path string) *pyjson.Object {
	if section, is := c.Value(path).(*pyjson.Object); is {
		return section
	}
	return &pyjson.Object{}
}

// Text is the text at a path, or fallback.
func (c *Config) Text(path, fallback string) string {
	if text, is := c.Value(path).(string); is {
		return text
	}
	return fallback
}

// Number is the number at a path, or fallback.
func (c *Config) Number(path string, fallback float64) float64 {
	if x, is := pyjson.Number(c.Value(path)); is {
		return x
	}
	return fallback
}

// Whole is the whole number at a path, or fallback.
func (c *Config) Whole(path string, fallback int) int {
	if n, is := pyjson.Whole(c.Value(path)); is {
		return int(n)
	}
	return fallback
}

// On is the switch at a path, or fallback.
func (c *Config) On(path string, fallback bool) bool {
	if on, is := c.Value(path).(bool); is {
		return on
	}
	return fallback
}

// Rule is the settings (rule_config) of the first rule of trade.rules of a type; nil when there is none.
func (c *Config) Rule(kind string) *pyjson.Object {
	rules, _ := c.Value("trade.rules").([]any)
	for _, rule := range rules {
		if object, is := rule.(*pyjson.Object); is && object.Get("rule_type") == kind {
			settings, _ := object.Get("rule_config").(*pyjson.Object)
			return settings
		}
	}
	return nil
}

// Lay puts a value at a path, in memory only: a credential read from PostgreSQL over the place it had in the file, so
// that what reads it there reads it as before. Whoever was reading goes on with what it had.
func (c *Config) Lay(path string, value any) {
	for {
		before := c.data.Load()
		if c.data.CompareAndSwap(before, laid(before, strings.Split(path, "."), value)) {
			return
		}
	}
}

// laid is a copy of an object with a value at a path, each object on the way there a copy too.
func laid(object *pyjson.Object, path []string, value any) *pyjson.Object {
	if len(path) > 1 {
		child, _ := object.Get(path[0]).(*pyjson.Object)
		value = laid(child, path[1:], value)
	}
	return object.Clone().Set(path[0], value)
}

// KindOf is the class of the Python's error that an error of Load stands for.
func KindOf(err error) string {
	var crash *Crash
	if errors.As(err, &crash) {
		return crash.Kind
	}
	if kind, _ := pytext.OSErrorKind(err); kind != "" {
		return kind
	}
	if strings.HasPrefix(err.Error(), "Config file not found: ") {
		return "FileNotFoundError"
	}
	return "ValueError"
}
