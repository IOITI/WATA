package uploads

import (
	"encoding/hex"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/reference"
)

func TestAFileIsTakenAsPythonTakesIt(t *testing.T) {
	type question struct {
		Name, Data, Said string
		Want             []string
	}
	secrets := &logging.Secrets{}
	reference.Each(t, "checked", func(q question) error {
		data, err := hex.DecodeString(q.Data)
		if err != nil {
			t.Fatal(err)
		}
		if got := SaidName(q.Name); got != q.Said {
			return reference.Different("name of "+q.Name, got, q.Said)
		}
		got := []string{"", "", "", "", ""}
		if file, err := Check(q.Name, data, secrets.Redact); err != nil {
			got[4] = err.Error()
		} else {
			got = []string{file.Kind, file.MediaType, hex.EncodeToString(file.Data), strconv.Itoa(file.Masked), ""}
		}
		if !slices.Equal(got, q.Want) {
			return reference.Different(q.Name+" "+q.Data, got, q.Want)
		}
		return nil
	})
}
