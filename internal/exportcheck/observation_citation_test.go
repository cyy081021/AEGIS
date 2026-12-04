package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

func citation(index int, kind string, id int64) questionCitation {
	return questionCitation{index: index, ref: question.EvidenceRef{Kind: kind, ID: id}}
}

// The state lists observations by label; the citation number moves as sources are
// re-attached. Without an explicit mapping a run guessed obs:2 -> citation 2 while
// the source sat at 8, was refused, and lost the defect it had just observed.
func TestObservationCitationMapNamesEveryObservation(t *testing.T) {
	usable := []questionCitation{
		citation(8, "observation", 2),
		citation(6, "observation", 3),
		citation(7, "execution_output", 9),
		citation(4, "observation", 4),
	}
	got := observationCitationMap(usable)
	want := "obs:2=citation 8, obs:3=citation 6, obs:4=citation 4"
	if got != want {
		t.Fatalf("mapping = %q, want %q", got, want)
	}
}

func TestObservationCitationMapIgnoresSourcesThatAreNotObservations(t *testing.T) {
	if got := observationCitationMap([]questionCitation{citation(1, "execution_output", 3), citation(2, "material", 1)}); got != "" {
		t.Fatalf("a turn without observations produced a mapping: %q", got)
	}
	if got := observationCitationMap(nil); got != "" {
		t.Fatalf("nil sources produced a mapping: %q", got)
	}
}

func TestObservationCitationMapIsStableAcrossOrdering(t *testing.T) {
	first := observationCitationMap([]questionCitation{citation(5, "observation", 7), citation(2, "observation", 2)})
	second := observationCitationMap([]questionCitation{citation(2, "observation", 2), citation(5, "observation", 7)})
	if first != second || !strings.HasPrefix(first, "obs:2=citation 2") {
		t.Fatalf("mapping depends on input order: %q vs %q", first, second)
	}
}
