package contextmanager

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type replayResearchMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// TestCompactSealedResearchContext changes only the research state message.
// The archived authority, selection and historical messages are already sealed.
func TestCompactSealedResearchContext(t *testing.T) {
	for _, archive := range []string{"export-capacity-8192", "export-native-final", "counter-formal", "counter-followup", "counter-followup-variant"} {
		t.Run(archive, func(t *testing.T) {
			replayCompactArchive(t, archive)
		})
	}
}

func replayCompactArchive(t *testing.T, name string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "verification", "context-experiment-a04", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var archive struct {
		Ledgers []struct {
			Effective  string            `json:"effective_messages_utf8"`
			InputSHA   string            `json:"input_sha256"`
			SourceRefs []json.RawMessage `json:"source_refs"`
		} `json:"invocation_ledgers"`
	}
	if err = json.Unmarshal(raw, &archive); err != nil {
		t.Fatal(err)
	}
	results := make([]json.RawMessage, 0, len(archive.Ledgers))
	for _, ledger := range archive.Ledgers {
		var messages []replayResearchMessage
		if err = json.Unmarshal([]byte(ledger.Effective), &messages); err != nil {
			t.Fatal(err)
		}
		if sumHex([]byte(ledger.Effective)) != ledger.InputSHA {
			t.Fatal("sealed message digest mismatch")
		}
		index := len(messages) - len(ledger.SourceRefs) - 2
		selected := make([]ResearchCitation, 0, len(ledger.SourceRefs))
		for _, msg := range messages[index+1 : len(messages)-1] {
			var source struct {
				ResolvedFixedSource
				Citation int `json:"citation_index"`
			}
			if err = json.Unmarshal([]byte(msg.Content), &source); err != nil {
				t.Fatal(err)
			}
			selected = append(selected, ResearchCitation{source.Citation, source.ResolvedFixedSource})
		}
		var old researchStateView
		if err = json.Unmarshal([]byte(messages[index].Content), &old); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(old)
		if err != nil || !bytes.Equal(encoded, []byte(messages[index].Content)) {
			t.Fatalf("A04 renderer shape changed: %v", err)
		}
		compact := compactResearchState(old, selected)
		restoreCompactView(t, old, compact, selected)
		projection, err := json.Marshal(compact)
		if err != nil {
			t.Fatal(err)
		}
		messages[index].Content = string(projection)
		result, err := json.Marshal(messages)
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, result)
	}
	if out := os.Getenv("AEGIS_A05_REPLAY_DIR"); out != "" {
		data, err := json.Marshal(results)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(out, name+".json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func restoreCompactView(t *testing.T, old researchStateView, compact compactResearchView, sources []ResearchCitation) {
	t.Helper()
	var sent struct {
		researchStateView
		Presentation string                   `json:"presentation"`
		Acceptance   []compactResearchNote    `json:"acceptance_conditions"`
		Observations []compactObservationView `json:"observations"`
	}
	data, err := json.Marshal(compact)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &sent); err != nil {
		t.Fatal(err)
	}
	restored := sent.researchStateView
	restored.Instructions = researchStateInstructions
	byIndex := make(map[int]ResolvedFixedSource)
	for _, source := range sources {
		if _, exists := byIndex[source.Index]; exists {
			t.Fatal("duplicate current citation")
		}
		byIndex[source.Index] = source.Source
	}
	if sent.Acceptance != nil {
		restored.Acceptance = make([]ResearchNote, 0, len(sent.Acceptance))
	}
	for _, note := range sent.Acceptance {
		text := note.Text
		if note.Citation != 0 {
			source := byIndex[note.Citation]
			text = source.Content
			if acceptanceCitation(ResearchNote{note.Record, text}, sources) != note.Citation {
				t.Fatal("acceptance from the wrong version, range or document")
			}
		}
		restored.Acceptance = append(restored.Acceptance, ResearchNote{note.Record, text})
	}
	if sent.Observations != nil {
		restored.Observations = make([]researchObservationView, 0, len(sent.Observations))
	}
	for _, obs := range sent.Observations {
		restore := researchObservationView{ResearchObservation: ResearchObservation{
			Record: obs.Record, Relation: obs.Relation, Source: byIndex[obs.Citation].FixedSourceV2, Execution: obs.Execution,
		}, Citation: obs.Citation, InputCitation: obs.InputCitation}
		if obs.InputCitation != 0 {
			pin := byIndex[obs.InputCitation].FixedSourceV2
			restore.Input = &pin
		}
		restored.Observations = append(restored.Observations, restore)
	}
	if sent.Presentation != CompactResearchPresentation || !reflect.DeepEqual(old, restored) {
		t.Fatal("material difference after reconstruction from wire JSON and current sources")
	}
}
