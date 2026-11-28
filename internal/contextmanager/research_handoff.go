package contextmanager

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// HistoricalResearch is the recorded state at one completed invocation.
// Citations resolve against that invocation's retained sources.
type HistoricalResearch struct {
	ResearchStateStamp
	Goal         *ResearchNote            `json:"goal"`
	Amendments   []ResearchNote           `json:"user_amendments"`
	Acceptance   []compactResearchNote    `json:"acceptance_conditions"`
	Versions     []ResearchNote           `json:"applicable_versions"`
	Observations []compactObservationView `json:"observations"`
	Open         []ResearchNote           `json:"unresolved"`
	Experiments  []historicalExperiment   `json:"experiments"`
}

type historicalExperiment struct {
	Record ResearchRecordRef `json:"record"`
	State  string            `json:"state"`
}

// ReadHistoricalResearch reads the app-authored state slot in an already
// verified ledger. Historical notes do not assert a current finding status.
func ReadHistoricalResearch(project int64, content string, citations int) (*HistoricalResearch, error) {
	if !strings.HasPrefix(content, "{\"contract\":\"research-working-state@") {
		return nil, nil
	}
	var view HistoricalResearch
	if err := json.Unmarshal([]byte(content), &view); err != nil {
		return nil, platform.ErrConflict
	}
	if view.Contract != ResearchStateContract || view.ProjectID != project || !validDigest(view.StateSHA) ||
		!validResearchRef(view.Revision) || (view.Presentation != "" && view.Presentation != CompactResearchPresentation) {
		return nil, platform.ErrConflict
	}
	for _, obs := range view.Observations {
		if !validResearchRef(obs.Record) || obs.Citation < 1 || obs.Citation > citations ||
			obs.InputCitation < 0 || obs.InputCitation > citations ||
			!slices.Contains([]string{"supports", "refutes", "unclassified"}, obs.Relation) {
			return nil, platform.ErrConflict
		}
	}
	for _, condition := range view.Acceptance {
		if !validResearchRef(condition.Record) || condition.Citation < 0 || condition.Citation > citations {
			return nil, platform.ErrConflict
		}
	}
	return &view, nil
}
