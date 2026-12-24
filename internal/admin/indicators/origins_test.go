package indicators

import (
	"errors"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// Where a script came from is kept beside the scripts, carried to one made from it, and for one with no record said by
// its header, read once a version.
func TestWhereAScriptCameFrom(t *testing.T) {
	folder := t.TempDir()
	o := NewOrigins(folder)
	const id, copied = "0123456789ab", "ba9876543210"
	for _, bad := range []string{"../origins", "0123456789AB", "", "0123456789abc"} {
		if o.Record(bad, pyjson.Obj("provider", "luxalgo")) == nil {
			t.Error("recorded", bad)
		}
	}
	reads := 0
	header := func() (string, error) {
		reads++
		return "//@version=6\n// © LuxAlgo\nindicator(\"x\")\n", nil
	}
	if o.Of(id, 3, header) == nil || o.Of(id, 3, header).Get("derived") != true || reads != 1 {
		t.Error("its header, read once", reads)
	}
	if o.Of(copied, 1, func() (string, error) { return "", errors.New("gone") }) != nil {
		t.Error("said of a source that cannot be read")
	}
	if err := o.Record(id, pyjson.Obj("provider", "luxalgo", "slug", "tri-star")); err != nil {
		t.Fatal(err)
	}
	if o.Of(id, 4, header).Get("slug") != "tri-star" || reads != 1 {
		t.Error("the record is what is said", reads)
	}
	if err := o.Carry("000000000000", copied); err != nil || o.Get(copied) != nil {
		t.Error("carried from nothing", err)
	}
	if err := o.Carry(id, copied); err != nil || NewOrigins(folder).Get(copied).Get("from_script") != id {
		t.Error("not carried", err)
	}
}
