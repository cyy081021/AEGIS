package exportcheck

import (
	"errors"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

// A corpus is authorised material, not a schedule: the model may go and read any
// entry, because the plan authorised the set rather than picking the steps.
func corpusPlan() Plan {
	return Plan{
		Tools: []ToolPlan{
			{Control: "read_material", Tool: MaterialReadTool,
				Inputs: []workflow.ArtifactBinding{bind("program", 1), bind("protocol", 2)}},
			{Control: "compare_roles", Tool: "authz-matrix",
				Inputs: []workflow.ArtifactBinding{bind("program", 3), bind("protocol", 4), bind("target", 5)}},
		},
		Corpus: []CorpusEntry{
			{Name: "vpn_log", Artifact: bind("target", 6)},
			{Name: "idp_audit", Artifact: bind("target", 7)},
		},
	}
}

func TestCorpusBecomesOneControlPerAuthorisedMaterial(t *testing.T) {
	plan := corpusPlan()
	if err := plan.validateCorpus(); err != nil {
		t.Fatalf("a well-formed corpus must validate: %v", err)
	}
	controls := plan.controls()
	byName := map[string]fixedControl{}
	for _, control := range controls {
		byName[control.name] = control
	}
	for _, want := range []string{"read_vpn_log", "read_idp_audit", "compare_roles"} {
		if _, ok := byName[want]; !ok {
			t.Fatalf("control %q is missing: %+v", want, byName)
		}
	}
	// The bare reader has no material to read, so offering it would guarantee a
	// failure the model cannot avoid.
	if _, offered := byName["read_material"]; offered {
		t.Fatalf("an unusable reader control was offered: %+v", byName)
	}
	idp := byName["read_idp_audit"]
	if idp.capability != MaterialReadTool {
		t.Fatalf("the derived control uses %q", idp.capability)
	}
	if len(idp.inputs) != 3 || idp.inputs[2].Role != "target" || idp.inputs[2].ID != 7 {
		t.Fatalf("the derived control does not carry the authorised material: %+v", idp.inputs)
	}
}

func TestCorpusControlsAreBriefed(t *testing.T) {
	briefs := corpusPlan().controlBriefs()
	seen := map[string]bool{}
	for _, brief := range briefs {
		seen[brief.Control] = true
	}
	if !seen["read_vpn_log"] || !seen["read_idp_audit"] {
		t.Fatalf("the model was not told about the authorised materials: %+v", briefs)
	}
}

// An authorisation nobody can exercise is worse than none: it looks usable.
func TestCorpusWithoutAReaderIsRefused(t *testing.T) {
	plan := corpusPlan()
	plan.Tools = plan.Tools[1:]
	if err := plan.validateCorpus(); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a corpus with no reader must be refused: %v", err)
	}
}

func TestCorpusEntryNamesMustBeUsableAndUnique(t *testing.T) {
	bad := corpusPlan()
	bad.Corpus[0].Name = "VPN Log"
	if err := bad.validateCorpus(); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("an unusable control name must be refused: %v", err)
	}
	duplicated := corpusPlan()
	duplicated.Corpus[1].Name = duplicated.Corpus[0].Name
	if err := duplicated.validateCorpus(); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("a duplicated name must be refused: %v", err)
	}
}

func TestCorpusEntriesMustBeRealBindings(t *testing.T) {
	plan := corpusPlan()
	plan.Corpus[0].Artifact = workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: 0, Version: 1}
	if err := plan.validateCorpus(); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("an unbound artifact must be refused: %v", err)
	}
}

// The corpus must not quietly widen the question ledger's obligations.
func TestCorpusDoesNotChangeQuestionRules(t *testing.T) {
	ledger := question.NewLedger()
	if _, err := ledger.Raise(question.Question{
		Key: "q", Statement: "s", Origin: question.OriginAgent, RaisedBy: "obs:1",
		Checks: []question.Check{{Kind: question.CheckExclude}},
	}); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := ledger.Close("q", question.Answered, ""); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("having more material must not lower the bar for a conclusion: %v", err)
	}
}

// The menu the model sees and the catalogue used to accept its choice must be the
// same list, or the model can pick an entry the platform then refuses.
func TestCatalogueMatchesTheVisibleMenu(t *testing.T) {
	plan := corpusPlan()
	catalogue := plan.actionCatalogue()
	for _, want := range []string{"read_vpn_log", "read_idp_audit", "compare_roles"} {
		if _, ok := catalogue[want]; !ok {
			t.Fatalf("the catalogue is missing %q: %+v", want, catalogue)
		}
	}
	if _, offered := catalogue["read_material"]; offered {
		t.Fatalf("the catalogue offers the unusable reader: %+v", catalogue)
	}
}
