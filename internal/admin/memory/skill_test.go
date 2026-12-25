package memory

import (
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/skill"
)

// A review made with the Claude Desktop skill (skills/wata-backtest-optimizer) writes a status that the memory takes.
func TestTheSkillsReviewsAreTheMemorys(t *testing.T) {
	var said []string
	for _, row := range skill.Table(t, skill.Text(t, "references/review.md"), "## 4. Classify") {
		said = append(said, strings.Trim(row[1], "`"))
	}
	if !slices.Equal(said, reviews) {
		t.Errorf("a review says %q, and the memory takes %q", said, reviews)
	}
}
