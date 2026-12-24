package actions

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/pyjson"
)

type card struct{ proposed.Agent }

func (card) PendingAction(string, string, string) (*proposed.Action, error) {
	return &proposed.Action{Parts: pyjson.Obj("position_id", "5001")}, nil
}

// A close proposed closes the position it names alone: refused before anything is read or sent.
func TestACardClosesItsOwnPositionAlone(t *testing.T) {
	pages := &Pages{Proposed: &proposed.Actions{Agent: card{}}}
	address := "20261030-150000-abcdef/p00000001"
	var in struct {
		Body struct {
			Proposal *string `json:"proposal" max_length:"40"`
			Position string  `json:"position_id" min_length:"1" max_length:"64"`
		} `body:"json"`
	}
	in.Body.Proposal, in.Body.Position = &address, "5002"

	_, err := pages.close(httptest.NewRequest("POST", "/api/actions/close-position", nil), &in)

	if err == nil || !strings.Contains(err.Error(), "another position") {
		t.Fatal(err)
	}
}
