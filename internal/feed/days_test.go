package feed

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
)

func TestTheSameBarsGiveTheSameBytes(t *testing.T) {
	var rows bars.Rows
	for number := range int64(8640) {
		bid := 25000 + float64(number%977)/4
		side := func(more float64) bars.OHLC {
			return bars.OHLC{Open: bid + more, High: bid + more + 2, Low: bid + more - 1.5, Close: bid + more + 0.25}
		}
		rows.Add(946_684_800+10*number, side(0), side(0.7), number%40)
	}
	name, folder := "US Tech 100", t.TempDir()
	of := recorded{Instrument: capital.Instrument{Epic: "US100", Label: "us100"}, id: 3, name: &name}
	var written [][]byte
	for _, file := range []string{"one.csv.gz", "another.csv.gz"} {
		path := filepath.Join(folder, "bars", file)
		if err := writeDay(path, of, rows); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		written = append(written, content)
	}
	if !bytes.Equal(written[0], written[1]) {
		t.Error("the same bars gave other bytes")
	}
	content, err := gzip.NewReader(bytes.NewReader(written[0]))
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(content)
	if err != nil || content.Name != "" || !content.ModTime.IsZero() || strings.Count(string(text), "\r\n") != 1+rows.Len() {
		t.Errorf("%q of %v, %d lines, %v", content.Name, content.ModTime, strings.Count(string(text), "\r\n"), err)
	}
	if left, err := os.ReadDir(filepath.Join(folder, "bars")); err != nil || len(left) != 2 {
		t.Errorf("in the folder: %v, %v", left, err)
	}
}
