// Package jsonfile is what WATA keeps outside its database: a value of JSON in a file, written whole or not at all, and
// records of one value a line, which only grow.
package jsonfile

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/IOITI/wata/internal/pyjson"
)

// Read gives the value of a file.
func Read(path string) (any, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return pyjson.Unmarshal(content)
}

// Object gives the object of a file.
func Object(path string) (*pyjson.Object, error) {
	value, err := Read(path)
	if err != nil {
		return nil, err
	}
	object, is := value.(*pyjson.Object)
	if !is {
		return nil, fmt.Errorf("%s holds no object", filepath.Base(path))
	}
	return object, nil
}

// List gives the list of a file.
func List(path string) ([]any, error) {
	value, err := Read(path)
	if err != nil {
		return nil, err
	}
	list, is := value.([]any)
	if !is {
		return nil, fmt.Errorf("%s holds no list", filepath.Base(path))
	}
	return list, nil
}

// There says whether a file is there.
func There(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Write puts a value in a file, in place of what it held. Whoever reads it finds the one or the other, never a part.
func Write(path string, value any, style pyjson.Style) error {
	text, err := pyjson.Marshal(value, style)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	partial := path + ".part"
	if err := os.WriteFile(partial, text, 0o644); err != nil { //nolint:gosec // read by the services beside
		return err
	}
	return os.Rename(partial, path)
}

// Append adds a value to a record, on a line of its own, in a file and a folder made if they are not there.
func Append(path string, value any, style pyjson.Style) error {
	text, err := pyjson.Marshal(value, style)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // read by the services beside
	if err != nil {
		return err
	}
	_, err = file.Write(append(text, '\n'))
	return errors.Join(err, file.Close())
}

// Lines gives the values of a record, in order, but for the lines that hold none.
func Lines(path string) ([]any, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var values []any
	for line := range bytes.SplitSeq(content, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if value, err := pyjson.Unmarshal(line); err == nil {
			values = append(values, value)
		}
	}
	return values, nil
}
