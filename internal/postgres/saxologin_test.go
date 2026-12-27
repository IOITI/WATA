package postgres_test

import (
	"testing"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestACodeGivenBackIsTakenAgain(t *testing.T) {
	db := postgrestest.New(t).Open(t, nil)
	ctx := t.Context()
	hands := func(code string) {
		t.Helper()
		if err := db.HandOverSaxoCode(ctx, "live", pyjson.Obj("code", code), "10.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	takes := func(role, code string) {
		t.Helper()
		sealed, err := db.ClaimSaxoCode(ctx, "live", role)
		if err != nil || sealed.Text("code") != code {
			t.Fatalf("%s takes %v (%v), and not %q", role, sealed, err, code)
		}
	}
	gives := func(role string) {
		t.Helper()
		if err := db.GiveSaxoCodeBack(ctx, "live", role); err != nil {
			t.Fatal(err)
		}
	}
	hands("first")
	takes("trader", "first")
	takes("trader", "")
	gives("price_recorder") // which did not take it
	takes("position_monitor", "")
	gives("trader")
	takes("position_monitor", "first")
	hands("second") // meanwhile
	gives("position_monitor")
	takes("trader", "second")
	takes("trader", "")
}
