package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func digestFor(seed string) string { return strings.Repeat(seed, 64)[:64] }

func TestCommissionRejectsChangedBindingsBeforeFreeze(t *testing.T) {
	input := CommissionInput{Kind: "artifact", ArtifactID: 18, Version: 2}
	body := CommissionInput{Kind: "body"}
	req := CommissionRequest{Materials: []CommissionMaterial{
		{MaterialID: 30, Inputs: []CommissionInput{body, input}},
		{MaterialID: 90, Inputs: []CommissionInput{body}},
	}}
	selected := commissionSelection{
		corpus: []CorpusEntry{{Name: inputControlName(30, input), Artifact: workflow.ArtifactBinding{
			ID: 18, Version: 2, Role: "target", Kind: "artifact", SHA256: workflow.SHA256("attachment")}}},
		bodies: map[int64]string{30: "same text", 90: "same text"},
	}
	prior := commissionPlan(req, PinRef{}, ManifestPin{}, PinRef{}, ToolPin{}, 1, []CorpusEntry{
		selected.corpus[0],
		{Name: inputControlName(30, body), Artifact: workflow.ArtifactBinding{ID: 28, Version: 1, SHA256: workflow.SHA256("same text")}},
		{Name: inputControlName(90, body), Artifact: workflow.ArtifactBinding{ID: 29, Version: 1, SHA256: workflow.SHA256("same text")}},
	}, 4, 2, 120)
	if !selected.sameInputs(req, prior) {
		t.Fatal("unchanged request rejected")
	}
	for name, mutate := range map[string]func(*Plan){
		"mode":                      func(p *Plan) { p.IncludeOriginals = true },
		"removed":                   func(p *Plan) { p.Corpus = nil },
		"duplicate":                 func(p *Plan) { p.Corpus = append(p.Corpus, p.Corpus[0]) },
		"other tool":                func(p *Plan) { p.Tools = nil },
		"edition":                   func(p *Plan) { p.Corpus[0].Artifact.Version++ },
		"other artifact":            func(p *Plan) { p.Corpus[0].Artifact.ID++ },
		"body changed":              func(p *Plan) { p.Corpus[2].Artifact.SHA256 = workflow.SHA256("revision") },
		"same bytes other material": func(p *Plan) { p.Corpus[1], p.Corpus[2] = p.Corpus[2], p.Corpus[1] },
	} {
		p := prior
		p.Corpus = append([]CorpusEntry(nil), prior.Corpus...)
		mutate(&p)
		if selected.sameInputs(req, p) {
			t.Errorf("did not reject %s", name)
		}
	}
}

func TestCommissionBriefClassificationRequiresGoalBinding(t *testing.T) {
	key, goal := "demo", "整理资料"
	name, artifact := commissionBriefPrefix+key, commissionGoalArtifact+key
	body := commissionBrief(goal, "仅查看已选原文")
	v := CommissionAttachmentVersion{Version: 1, Filename: commissionGoalFilename, SHA256: workflow.SHA256(goal)}
	if !linkedCommissionBrief(name, body, artifact, v, goal) {
		t.Fatal("matching brief and attached graph goal were missed")
	}
	if linkedCommissionBrief(name, body, artifact, v, "") ||
		linkedCommissionBrief(name+"2", body, artifact, v, goal) ||
		linkedCommissionBrief(name, body, artifact+"2", v, goal) ||
		linkedCommissionBrief(name, "客户自建资料", artifact, v, goal) ||
		linkedCommissionBrief(name, commissionBrief("另一事项", "核对资料"), artifact, v, goal) ||
		linkedCommissionBrief(name, commissionHeading(goal), artifact, v, goal) {
		t.Fatal("missing or unrelated goal was mistaken for a commission brief")
	}
	v.Version = 2
	if linkedCommissionBrief(name, body, artifact, v, goal) {
		t.Fatal("new attachment version was mistaken for the original goal")
	}
	v.Version, v.SHA256 = 1, workflow.SHA256("其他内容")
	if linkedCommissionBrief(name, body, artifact, v, goal) {
		t.Fatal("different bytes were mistaken for the original goal")
	}
}

func TestInputControlNameIsStableAndValid(t *testing.T) {
	names := map[string]bool{}
	for _, input := range []CommissionInput{
		{Kind: "body"},
		{Kind: "artifact", ArtifactID: 31, Version: 2},
		{Kind: "artifact", ArtifactID: 4, Version: 1},
	} {
		for _, material := range []int64{3, 104} {
			got := inputControlName(material, input)
			if !validControlName(got) || !validControlName("read_"+got) {
				t.Fatalf("input %+v on material %d produced an invalid control name %q", input, material, got)
			}
			if names[got] {
				t.Fatalf("control name %q is not unique", got)
			}
			names[got] = true
		}
	}
	if inputControlName(3, CommissionInput{Kind: "artifact", ArtifactID: 31, Version: 2}) !=
		inputControlName(3, CommissionInput{Kind: "artifact", ArtifactID: 31, Version: 1}) {
		t.Fatal("a control name must not depend on which version of an attachment is selected")
	}
	twoVersions := validCommissionRequest()
	twoVersions.Materials = []CommissionMaterial{{MaterialID: 3, Inputs: []CommissionInput{
		{Kind: "artifact", ArtifactID: 31, Version: 1}, {Kind: "artifact", ArtifactID: 31, Version: 2},
	}}}
	if err := validateCommissionRequest(twoVersions); err == nil {
		t.Fatal("two versions of one attachment must be rejected instead of colliding on one control")
	}
}

func TestCommissionBriefCarriesGoalAndScope(t *testing.T) {
	body := commissionBrief("审阅这份源码", "只读分析，不得执行外部请求")
	for _, want := range []string{"审阅这份源码", "只读分析，不得执行外部请求", "研究目标", "授权范围"} {
		if !strings.Contains(body, want) {
			t.Fatalf("brief is missing %q: %q", want, body)
		}
	}
	if commissionBrief("a", "b") != commissionBrief("a", "b") {
		t.Fatal("brief must be deterministic")
	}
}

func TestCommissionEnvelope(t *testing.T) {
	calls, executions, wall, err := commissionEnvelope(nil)
	if err != nil || calls != 4 || executions != 2 || wall != 300 {
		t.Fatalf("omitted envelope must keep the historic one, got %d/%d/%d err=%v", calls, executions, wall, err)
	}
	calls, executions, wall, err = commissionEnvelope(&BudgetLimits{MaxCalls: 2, MaxExecutions: 1, WallSeconds: 60})
	if err != nil || calls != 2 || executions != 1 || wall != 60 {
		t.Fatalf("a declared envelope must be used as given, got %d/%d/%d err=%v", calls, executions, wall, err)
	}
	if _, _, _, err = commissionEnvelope(&BudgetLimits{MaxCalls: MaxDeclarableCalls + 1}); err == nil {
		t.Fatal("an envelope beyond the declarable ceiling must be rejected")
	}
	if _, _, _, err = commissionEnvelope(&BudgetLimits{WallSeconds: 10}); err == nil {
		t.Fatal("a wall clock below the plan minimum must be rejected")
	}
	if _, _, _, err = commissionEnvelope(&BudgetLimits{MaxCalls: -1}); err == nil {
		t.Fatal("a negative envelope must be rejected")
	}
}

func validCommissionRequest() CommissionRequest {
	return CommissionRequest{
		RequestKey:         "commission-1",
		Goal:               "审阅这份源码",
		AuthorizationScope: "只读分析",
		Materials: []CommissionMaterial{
			{MaterialID: 3, Inputs: []CommissionInput{{Kind: "body"}, {Kind: "artifact", ArtifactID: 31, Version: 2}}},
			{MaterialID: 4, Inputs: []CommissionInput{{Kind: "artifact", ArtifactID: 40, Version: 1}}},
		},
	}
}

func TestValidateCommissionRequest(t *testing.T) {
	valid := validCommissionRequest()
	if err := validateCommissionRequest(valid); err != nil {
		t.Fatalf("a complete request must validate: %v", err)
	}
	tooLong := valid
	tooLong.Goal = strings.Repeat("目", CommissionGoalRunes+1)
	if err := validateCommissionRequest(tooLong); err == nil {
		t.Fatal("a goal beyond the purpose ceiling must be rejected")
	}
	blank := valid
	blank.AuthorizationScope = "   "
	if err := validateCommissionRequest(blank); err == nil {
		t.Fatal("an empty scope must be rejected")
	}
	none := valid
	none.Materials = nil
	if err := validateCommissionRequest(none); err == nil {
		t.Fatal("a commission without material must be rejected")
	}
	unselected := valid
	unselected.Materials = []CommissionMaterial{{MaterialID: 3}}
	if err := validateCommissionRequest(unselected); err == nil {
		t.Fatal("a material without an explicit input must be rejected")
	}
	ambiguous := valid
	ambiguous.Materials = []CommissionMaterial{{MaterialID: 3, Inputs: []CommissionInput{{Kind: "artifact"}}}}
	if err := validateCommissionRequest(ambiguous); err == nil {
		t.Fatal("an artifact input without identity must be rejected")
	}
	duplicate := valid
	duplicate.Materials = []CommissionMaterial{{MaterialID: 3, Inputs: []CommissionInput{
		{Kind: "artifact", ArtifactID: 31, Version: 2}, {Kind: "artifact", ArtifactID: 31, Version: 2},
	}}}
	if err := validateCommissionRequest(duplicate); err == nil {
		t.Fatal("a repeated input must be rejected")
	}
	many := valid
	many.Materials = nil
	for i := 0; i <= CommissionInputLimit; i++ {
		many.Materials = append(many.Materials, CommissionMaterial{MaterialID: int64(i + 1),
			Inputs: []CommissionInput{{Kind: "artifact", ArtifactID: int64(i + 100), Version: 1}}})
	}
	if err := validateCommissionRequest(many); err == nil {
		t.Fatal("more inputs than the limit must be rejected")
	}
	badKey := valid
	badKey.RequestKey = "has space"
	if err := validateCommissionRequest(badKey); err == nil {
		t.Fatal("an invalid request key must be rejected")
	}
	badCost := valid
	badCost.CostBudget = "-1"
	if err := validateCommissionRequest(badCost); err == nil {
		t.Fatal("a malformed cost budget must be rejected")
	}
}

func TestValidCostBudget(t *testing.T) {
	for _, ok := range []string{"", "5", "5.00", "0.5", "123456789.1234"} {
		if !validCostBudget(ok) {
			t.Fatalf("%q must be accepted", ok)
		}
	}
	for _, bad := range []string{"-1", "5.00000", "1e3", "abc", " 5", "5 ", "1234567890"} {
		if validCostBudget(bad) {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}

func commissionFixture() (CommissionRequest, PinRef, ManifestPin, PinRef, ToolPin, []CorpusEntry) {
	req := validCommissionRequest()
	goal := PinRef{ID: 11, Version: 1, Key: "commission-commission-1", Label: req.Goal}
	manifest := ManifestPin{ID: 7, Version: 2, Profile: "research-step", ResultProfile: agentruntime.ResearchStep,
		Digest: digestFor("a"), Provider: "local", Model: "local-model", Capability: "words@1"}
	definition := PinRef{ID: 5, Version: 1, Key: "research-inputs"}
	tool := ToolPin{Tool: MaterialReadTool, Version: commissionToolVersion, Granted: true,
		Deployment: digestFor("b"), Protocol: digestFor("c"),
		Program:       workflow.ArtifactBinding{Kind: "artifact", Role: "program", ID: 29, Version: 1, SHA256: digestFor("b")},
		ProtocolInput: workflow.ArtifactBinding{Kind: "artifact", Role: "protocol", ID: 28, Version: 1, SHA256: digestFor("c")}}
	corpus := []CorpusEntry{
		{Name: inputControlName(3, CommissionInput{Kind: "body"}), Artifact: workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: 30, Version: 1, SHA256: digestFor("d")}},
		{Name: inputControlName(3, CommissionInput{Kind: "artifact", ArtifactID: 31, Version: 2}), Artifact: workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: 31, Version: 2, SHA256: digestFor("e")}},
		{Name: inputControlName(4, CommissionInput{Kind: "artifact", ArtifactID: 40, Version: 1}), Artifact: workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: 40, Version: 1, SHA256: digestFor("f")}},
	}
	return req, goal, manifest, definition, tool, corpus
}

func TestCommissionPlanPassesPlanValidation(t *testing.T) {
	req, goal, manifest, definition, tool, corpus := commissionFixture()
	req.CostBudget = "5.00"
	plan := commissionPlan(req, goal, manifest, definition, tool, 21, corpus, 4, 2, 300)
	if err := validatePlan(plan); err != nil {
		t.Fatalf("assembled plan must satisfy the existing plan contract: %v", err)
	}
	if plan.ResultProfile != agentruntime.ResearchStep || plan.FindingsContract != FindingAssessmentContractV2 {
		t.Fatalf("unexpected profile or findings contract: %q %q", plan.ResultProfile, plan.FindingsContract)
	}
	if plan.ResearchStateVersion != 0 || plan.QuestionSourcesContract != "" || plan.DelegationContract != "" {
		t.Fatal("a commission without delegation must not enable a delegated-only contract")
	}
	if plan.Tool != "" || plan.Normal != (workflow.ArtifactBinding{}) || plan.Missing != (workflow.ArtifactBinding{}) || plan.Counter != nil {
		t.Fatal("a declared tool set must not carry the legacy fixed fields")
	}
	if len(plan.Tools) != 1 || plan.Tools[0].Tool != MaterialReadTool || len(plan.Corpus) != 3 {
		t.Fatalf("unexpected tool or corpus shape: %+v", plan.Tools)
	}
	if plan.GoalID != goal.ID || plan.ManifestID != manifest.ID || plan.DefinitionID != definition.ID || plan.InitialSnapshotID != 21 {
		t.Fatal("the plan must pin exactly the resolved records")
	}
	if plan.CostBudget != "5.00" {
		t.Fatal("the configured cost budget must reach the stored plan")
	}
}

func TestCommissionPlanHonoursADeclaredEnvelope(t *testing.T) {
	req, goal, manifest, definition, tool, corpus := commissionFixture()
	req.Budget = &BudgetLimits{MaxCalls: 8, MaxExecutions: 4, WallSeconds: 600}
	plan := commissionPlan(req, goal, manifest, definition, tool, 21, corpus, 8, 4, 600)
	if err := validatePlan(plan); err != nil {
		t.Fatalf("a plan that declares and uses the same envelope must validate: %v", err)
	}
	over := commissionPlan(req, goal, manifest, definition, tool, 21, corpus, MaxDeclarableCalls+1, 4, 600)
	if err := validatePlan(over); err == nil {
		t.Fatal("a plan beyond the declarable ceiling must be rejected")
	}
}

func TestDocumentRoundOnlyOffersRemainingReads(t *testing.T) {
	req, goal, manifest, definition, tool, corpus := commissionFixture()
	p := commissionPlan(req, goal, manifest, definition, tool, 21, corpus, 4, 2, 300)
	r := run{plan: p}
	r.GoalLabel = "Compare the editions of \"Calendar\".\nList exceptions."
	assertState := func(wantReads, calls, executions int) string {
		t.Helper()
		text, err := roundMessage(r)
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Goal       string         `json:"goal"`
			Calls      int            `json:"model_calls_remaining_after_this"`
			Executions int            `json:"executions_remaining"`
			Controls   []ControlBrief `json:"available_controls"`
		}
		_, raw, ok := strings.Cut(text, "State and constraints: ")
		if !ok || json.Unmarshal([]byte(raw), &state) != nil ||
			state.Goal != r.GoalLabel || state.Calls != calls || state.Executions != executions ||
			state.Controls == nil || len(state.Controls) != wantReads {
			t.Fatalf("incorrect reader state: %s", text)
		}
		for _, name := range []string{"record_finding", "read_vpn_log", "current listing", "verified_integrity_skill", "severity_basis"} {
			if strings.Contains(text, name) {
				t.Errorf("irrelevant instruction %q", name)
			}
		}
		if !strings.Contains(text, "citation_index") || !strings.Contains(text, "-input") ||
			!strings.Contains(text, "summary") || strings.Contains(text, "action.tool") != (wantReads > 0) {
			t.Fatalf("missing answer guidance or stale action: %s", text)
		}
		var acts, finishes int
		for _, line := range strings.Split(text, "\n") {
			if !strings.HasPrefix(line, "{") {
				continue
			}
			example := strings.ReplaceAll(line, "<control>", "read_m3_body")
			step, err := agentruntime.ValidateResearchStepRaw([]byte(example))
			if err != nil {
				t.Fatalf("rendered example violates the wire contract: %s: %v", line, err)
			}
			switch step.Kind {
			case agentruntime.StepAct:
				acts++
				if step.Action == nil || step.Action.Tool != "read_m3_body" || step.Action.Arguments == nil || len(step.Action.Arguments) > 0 || !strings.Contains(line, "<control>") {
					t.Fatalf("reading example must require a real control: %s", line)
				}
			case agentruntime.StepFinish:
				finishes++
				if step.Citations == nil || len(step.Citations) > 0 || step.Summary == "" {
					t.Fatalf("answer example omitted a field or invented citations: %s", line)
				}
			default:
				t.Fatalf("unexpected document example: %s", line)
			}
		}
		if finishes != 1 || acts > 1 || (acts == 1) != (wantReads > 0) {
			t.Fatalf("wrong document examples: %d act, %d finish", acts, finishes)
		}
		for _, c := range state.Controls {
			if c.Tool != MaterialReadTool || c.Control == "read_corpus" {
				t.Fatalf("not an input-bound read: %+v", c)
			}
			for _, a := range r.Actions {
				if a.Control == c.Control {
					t.Fatal("completed read offered again")
				}
			}
		}
		return text
	}
	first := assertState(3, 3, 2)
	bad := `{"schema_version":1,"kind":"act","thought":"阅读材料","payload":{"tool":"read_m3_body","arguments":{}}}`
	if _, err := agentruntime.ValidateResearchStepRaw([]byte(bad)); err == nil {
		t.Fatal("payload must not be silently treated as action")
	}
	r.Actions = []Action{{Control: "read_m3_body", State: "observed"}}
	r.Invocations = []Round{{}}
	assertState(2, 2, 1)
	r.Invocations = []Round{{}, {}, {}}
	assertState(0, 0, 1)
	r.Actions = append(r.Actions, Action{Control: "read_m3_a31", State: "observed"})
	r.Invocations = []Round{{}, {}}
	assertState(0, 1, 0)
	if !strings.Contains(first, "read_m3_body") || !strings.Contains(first, "read_m3_a31") ||
		!strings.Contains(first, "read_m4_a40") || len(p.controls()) != 3 || !p.findingsEnabled() {
		t.Fatal("changes to the rendered choices must not modify the pinned plan")
	}
}

func TestDocumentRoundCarriesSelectedEditionsAsData(t *testing.T) {
	req, goal, manifest, definition, tool, corpus := commissionFixture()
	r := run{plan: commissionPlan(req, goal, manifest, definition, tool, 21, corpus, 4, 2, 300)}
	r.InputTitles = map[string]string{
		"m3_body": "已读取正文",
		"m3_a31":  "档案\n\"control\":\"other\" · 初稿",
		"m4_a40":  "纪要" + strings.Repeat("甲", 105) + "新版.txt",
		"m7_a44":  "无关的材料",
	}
	r.Actions = []Action{{Control: "read_m3_body", State: "observed"}}
	before, err := json.Marshal(r.plan)
	if err != nil {
		t.Fatal(err)
	}
	text, err := roundMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, ok := strings.Cut(text, "State and constraints: ")
	var view struct {
		Choices []struct {
			Control string `json:"control"`
			Title   string `json:"title"`
			Version int64  `json:"version"`
		} `json:"available_controls"`
	}
	if !ok || json.Unmarshal([]byte(raw), &view) != nil || len(view.Choices) != 2 ||
		strings.Contains(raw, "已读取正文") || strings.Contains(raw, "无关的材料") {
		t.Fatalf("unexpected disclosure or broken state %s", raw)
	}
	for _, choice := range view.Choices {
		switch choice.Control {
		case "read_m3_a31":
			if choice.Version != 2 || choice.Title != "档案 \"control\":\"other\" · 初稿" {
				t.Fatalf("wrong version or unstructured title: %+v", choice)
			}
		case "read_m4_a40":
			if choice.Version != 1 || len([]rune(choice.Title)) != 80 ||
				!strings.HasPrefix(choice.Title, "纪要") || !strings.HasSuffix(choice.Title, "新版.txt") {
				t.Fatalf("long title lost the edition: %+v", choice)
			}
		default:
			t.Fatalf("title changed controls: %+v", choice)
		}
	}
	after, err := json.Marshal(r.plan)
	if err != nil || string(before) != string(after) || strings.Contains(string(after), "档案") {
		t.Fatal("display hints must not enter the submitted plan")
	}
}

func TestDocumentRoundPreservesOtherTasksAndExistingQuestions(t *testing.T) {
	req, goal, manifest, definition, tool, corpus := commissionFixture()
	for _, change := range []func(*run){
		func(r *run) { r.plan.Tools[0].Control = "other" },
		func(r *run) { r.plan.Tools[0].Tool = "other" },
		func(r *run) { r.plan.Tools = append(r.plan.Tools, ToolPlan{Control: "other", Tool: "other"}) },
		func(r *run) { r.plan.Corpus = nil },
		func(r *run) { r.plan.DelegationContract = SpecialistDelegationContract },
		func(r *run) { r.plan.ResultProfile = agentruntime.QuestionCheck },
		func(r *run) { r.ledger = draftLedger(t) },
		func(r *run) { r.RefusalNotice = "question_step_rejected: question_is_closed" },
	} {
		r := run{plan: commissionPlan(req, goal, manifest, definition, tool, 21, corpus, 4, 2, 300)}
		change(&r)
		if r.readingDocuments() {
			t.Fatal("narrow document wording used outside ordinary reading")
		}
	}
}

func TestEffectiveCeilingReadsOnlyCanonicalDefinitions(t *testing.T) {
	canonical := []string{"CHECK (((source_count >= 1) AND (source_count <= 256)))"}
	if got, ok := effectiveCeiling(canonical, "source_count"); !ok || got != 256 {
		t.Fatalf("canonical definition must be read, got %d ok=%v", got, ok)
	}
	restrictive := []string{
		"CHECK (((source_count >= 1) AND (source_count <= 256)))",
		"CHECK (((source_count >= 0) AND (source_count <= 16)))",
	}
	if got, ok := effectiveCeiling(restrictive, "source_count"); !ok || got != 16 {
		t.Fatalf("the restrictive constraint must win, got %d ok=%v", got, ok)
	}
	shaped := []string{"CHECK (((jsonb_typeof(sources) = 'array'::text) AND (jsonb_array_length(sources) >= 0) AND (jsonb_array_length(sources) <= 256) AND ((contract_version = 2) OR (jsonb_array_length(sources) > 0))))"}
	if got, ok := effectiveCeiling(shaped, "jsonb_array_length(sources)"); !ok || got != 256 {
		t.Fatalf("the stored fixed-source shape must be readable, got %d ok=%v", got, ok)
	}
	withOtherNumber := []string{"CHECK (((source_count >= 1) AND (source_count <= 256) AND (other <= 999999)))"}
	if got, ok := effectiveCeiling(withOtherNumber, "source_count"); !ok || got != 256 {
		t.Fatalf("an unrelated bound must not change the read ceiling, got %d ok=%v", got, ok)
	}
	cast := []string{"CHECK (((source_count)::bigint >= 1) AND ((source_count)::bigint <= 256))"}
	if got, ok := effectiveCeiling(cast, "source_count"); !ok || got != 256 {
		t.Fatalf("a cast form must still be read, got %d ok=%v", got, ok)
	}
	nested := []string{"CHECK ((((source_count >= 1) AND (source_count <= 256)) AND (other > 0)))"}
	if got, ok := effectiveCeiling(nested, "source_count"); !ok || got != 256 {
		t.Fatalf("a nested conjunction must still be read, got %d ok=%v", got, ok)
	}
	unreadable := []string{
		"CHECK ((source_count <= 256) OR (source_count <= 16))",
		"CHECK ((source_count <= 256) OR (id > 0))",
		"CHECK (NOT (source_count <= 256))",
		"CHECK (((source_count <= 256) OR (id > 0)) AND (other > 0))",
		"CHECK ((source_count <= 256) AND ((source_count <= 16) OR (id > 0)))",
		"CHECK ((source_count < 256))",
		"CHECK ((source_count = 256))",
		"CHECK ((source_count BETWEEN 1 AND 256))",
		"CHECK ((source_count <= other_count))",
	}
	for _, definition := range unreadable {
		if _, ok := effectiveCeiling([]string{definition}, "source_count"); ok {
			t.Fatalf("definition %q must be reported as unverified", definition)
		}
	}
	if _, ok := effectiveCeiling(canonical, "octet_length(request_body)"); ok {
		t.Fatal("an unrelated expression must not report a ceiling")
	}
	if _, ok := effectiveCeiling(nil, "source_count"); ok {
		t.Fatal("a missing constraint must not report a ceiling")
	}
}

func TestDatabaseCeilingBlockers(t *testing.T) {
	full := DatabaseCeilings{
		MessageRunes:         Ceiling{Expected: 200000, Actual: 200000, Recognized: true, Enforced: true},
		InvocationSources:    Ceiling{Expected: 256, Actual: 256, Recognized: true, Enforced: true},
		FixedSources:         Ceiling{Expected: 256, Actual: 256, Recognized: true, Enforced: true},
		ProviderRequestBytes: Ceiling{Expected: 1049600, Actual: 1049600, Recognized: true, Enforced: true},
	}
	if blockers := full.blockers(); len(blockers) != 0 {
		t.Fatalf("a database matching the source must report no blocker, got %v", blockers)
	}
	lower := full
	lower.FixedSources = Ceiling{Expected: 256, Actual: 16, Recognized: true, Enforced: false}
	if blockers := lower.blockers(); len(blockers) != 1 || blockers[0] != blockDatabaseCapacity {
		t.Fatalf("a lower database ceiling must block dispatch, got %v", blockers)
	}
	unreadable := full
	unreadable.MessageRunes = Ceiling{Expected: 200000}
	if blockers := unreadable.blockers(); len(blockers) != 1 || blockers[0] != blockDatabaseUnverified {
		t.Fatalf("an unreadable ceiling must be reported as unverified, got %v", blockers)
	}
}

func TestBodySelectorOnlyGroupsIdenticalSingleVersionBody(t *testing.T) {
	m := CommissionMaterialView{MaterialID: 3, BodyBytes: 30, BodySHA256: digestFor("a")}
	body := CommissionAttachment{ArtifactID: 6, Name: bodyArtifactName(3), Filename: bodyArtifactFilename(3), Latest: 1,
		Versions: []CommissionAttachmentVersion{{Version: 1, SHA256: m.BodySHA256, ByteLength: m.BodyBytes}}}
	if !sameFrozenBody(m, body) {
		t.Fatal("body selector lists its own frozen input twice")
	}
	for _, mutate := range []func(*CommissionAttachment){
		func(a *CommissionAttachment) { a.Name = "other" },
		func(a *CommissionAttachment) { a.Filename = "user.txt" },
		func(a *CommissionAttachment) { a.Versions[0].SHA256 = digestFor("b") },
		func(a *CommissionAttachment) { a.Versions[0].ByteLength++ },
		func(a *CommissionAttachment) { a.Latest++ },
		func(a *CommissionAttachment) { a.Versions = append(a.Versions, a.Versions[0]) },
	} {
		a := body
		a.Versions = append([]CommissionAttachmentVersion(nil), body.Versions...)
		mutate(&a)
		if sameFrozenBody(m, a) {
			t.Errorf("distinct or versioned attachment grouped as body: %+v", a)
		}
	}
}
