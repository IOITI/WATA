package postgres

import (
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestAnAddressIsReadAsPythonReadsIt(t *testing.T) {
	// What stands for the parts it does not say, there and here.
	for name, value := range map[string]string{"PGUSER": "of-the-system", "PGPASSFILE": "/no/such/file", "PGDATABASE": "", "PGPASSWORD": "", "PGSERVICE": "", "PGHOST": "", "PGPORT": ""} {
		t.Setenv(name, value)
	}
	type question struct {
		DSN      string `json:"dsn"`
		Host     string `json:"host"`
		Port     uint16 `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		Database string `json:"database"`
	}
	reference.Each(t, "addresses", func(c question) error {
		read, err := settingsOf(c.DSN)
		if err != nil {
			return reference.Different(c.DSN, err, c)
		}
		got := question{c.DSN, read.ConnConfig.Host, read.ConnConfig.Port, read.ConnConfig.User, read.ConnConfig.Password, read.ConnConfig.Database}
		if got != c {
			return reference.Different(c.DSN, got, c)
		}
		return nil
	})
}
