package coreb

import (
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"strings"
	"unicode/utf8"
)

// RecoverState is applied only after the previous invocation owner lock is gone.
// accepted has a persisted proof it was never dispatched; running is unknowable.
func RecoverState(state string) (next string, requeue bool) {
	switch state {
	case "accepted":
		return "accepted", true
	case "running":
		return "unknown", false
	default:
		return state, false
	}
}

func ValidDraft(d agentruntime.Draft, sourceCount int) bool {
	if sourceCount < 1 || sourceCount > 16 || strings.TrimSpace(d.Summary) == "" || !utf8.ValidString(d.Summary) || len([]rune(d.Summary)) > 2000 || len(d.Citations) < 1 || len(d.Citations) > sourceCount {
		return false
	}
	seen := map[int]bool{}
	for _, n := range d.Citations {
		if n < 1 || n > sourceCount || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}
