package jsonfile

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestAValueIsWrittenWholeOrNotAtAll(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if _, err := Read(path); !os.IsNotExist(err) || There(path) {
		t.Errorf("a file that is not there: %v", err)
	}
	value := pyjson.Obj("é", []any{int64(1), 1.0})
	if err := Write(path, value, pyjson.Style{Indent: 1, Unicode: true}); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(path); string(content) != "{\n \"é\": [\n  1,\n  1.0\n ]\n}" {
		t.Errorf("wrote %s", content)
	}
	if err := Write(path, math.NaN(), pyjson.Style{Finite: true}); err == nil {
		t.Error("NaN was written")
	}
	if read, err := Object(path); err != nil || len(read.Get("é").([]any)) != 2 {
		t.Errorf("read %v, %v", read, err)
	}
	if _, err := List(path); err == nil || err.Error() != "state.json holds no list" {
		t.Errorf("an object read as a list: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("left beside it: %v", entries)
	}
}

func TestARecordGrowsALineAtATime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "record.jsonl")
	for i := range 3 {
		if err := Append(path, pyjson.Obj("n", i), pyjson.Style{}); err != nil {
			t.Fatal(err)
		}
	}
	file, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = file.WriteString("\n{\"cut sho")
	_ = file.Close()
	content, _ := os.ReadFile(path)
	if want := "{\"n\": 0}\n{\"n\": 1}\n{\"n\": 2}\n"; !strings.HasPrefix(string(content), want) {
		t.Errorf("wrote %s", content)
	}
	if values, err := Lines(path); err != nil || len(values) != 3 {
		t.Errorf("read %v, %v", values, err)
	}
}
