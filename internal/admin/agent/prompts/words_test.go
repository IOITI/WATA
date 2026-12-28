package prompts

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

// The bar that a result must clear and the rules of Pine for WATA are said twice, to the AI agent and to Claude by its
// endpoint: in the same words, or the two would judge a run otherwise.
func TestTheBarAndTheRulesOfPineAreTheEndpointsWords(t *testing.T) {
	var offer struct{ Instructions string }
	if err := json.Unmarshal([]byte(reference.File(t, "internal/admin/endpoint/tools/offer.json")), &offer); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"do_not_believe", "pine_for_wata"} {
		if said := strings.TrimSpace(text(name)); said == "" || !strings.Contains(offer.Instructions, said) {
			t.Errorf("text/%s.txt is not, word for word, in the instructions of internal/admin/endpoint/tools/offer.json", name)
		}
	}
}
