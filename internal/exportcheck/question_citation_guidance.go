package exportcheck

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

// Guidance uses the same selected bytes and eligibility checks as admission.
// It never changes a model's locator or grants permission to execute an action.
func questionCitationGuidance(r run, selected []contextmanager.ResearchCitation) (string, error) {
	usable, err := questionSourcesForDecision(r, selected, agentruntime.QuestionProposal)
	if err != nil {
		return "", err
	}
	byIndex := make(map[int]questionCitation, len(usable))
	for _, item := range usable {
		byIndex[item.index] = item
	}
	var entries []string
	for _, entry := range selected {
		if item, ok := byIndex[entry.Index]; ok {
			locator := strconv.Itoa(entry.Index)
			if item.ref.Kind == "observation" {
				locator = evidenceLabel(item.ref)
			}
			entries = append(entries, fmt.Sprintf("%d (%s): raised_by=%q", entry.Index, item.ref.Kind, locator))
			continue
		}
		text := fmt.Sprintf("%d (%s): cannot raise a question", entry.Index, entry.Source.Kind)
		if entry.Source.Kind == "execution_output" {
			for _, action := range r.Actions {
				o := action.Observation
				if o == nil || entry.Source.ID != o.ArtifactID || entry.Source.Version != o.ArtifactVersion ||
					entry.Source.OriginalSHA256 != o.SHA256 || entry.Source.Output == nil || entry.Source.Output.ExecutionID != action.ExecutionID {
					continue
				}
				for _, item := range usable {
					if item.ref.Kind == "observation" && item.ref.ID == o.ObservationID {
						text += fmt.Sprintf("; use %q (citation %d) for this result", evidenceLabel(item.ref), item.index)
					}
				}
			}
		}
		entries = append(entries, text)
	}
	if len(entries) == 0 {
		return "No current source can raise a question.", nil
	}
	guidance := "For propose.raised_by, use this turn's mapping: " + strings.Join(entries, "; ") + ". Earlier citation numbers do not carry over."
	if mapping := observationCitationMap(usable); mapping != "" {
		// An action that derives its request from an observation has to name that
		// observation and cite its source. The state lists observations by label
		// only, so without this line the number has to be guessed: a run that
		// guessed obs:2 -> citation 2 while the source sat at 8 was refused and
		// lost everything it had already observed.
		guidance += " Observation labels and their citation this turn: " + mapping + "."
	}
	return guidance, nil
}

// observationCitationMap names every observation this turn offers and the
// citation number its source carries now. Labels are stable; numbers are not.
func observationCitationMap(usable []questionCitation) string {
	type pair struct {
		id    int64
		index int
	}
	var pairs []pair
	for _, item := range usable {
		if item.ref.Kind != "observation" {
			continue
		}
		pairs = append(pairs, pair{id: item.ref.ID, index: item.index})
	}
	if len(pairs) == 0 {
		return ""
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].id < pairs[j].id })
	parts := make([]string, 0, len(pairs))
	for _, item := range pairs {
		parts = append(parts, fmt.Sprintf("%s=citation %d", observationLabel(item.id), item.index))
	}
	return strings.Join(parts, ", ")
}
