package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/workflow"
)

func sourceCommissionRequest() CommissionRequest {
	return CommissionRequest{
		RequestKey:           "commission-source-1",
		Goal:                 "审阅完整源码快照并回答授权问题",
		AuthorizationScope:   "只读分析固定源码快照，不执行目标代码",
		SourceArchive:        &CommissionSourceArchive{MaterialID: 7, ArtifactID: 11, Version: 2},
		SpecialistManifestID: 2,
	}
}

func sourceCommissionTestPlan(calls, executions int) (Plan, workflow.ArtifactBinding) {
	archive := workflow.ArtifactBinding{Kind: "artifact", Role: "source_archive", ID: 11, Version: 2,
		SHA256: workflow.SHA256("source archive")}
	req := sourceCommissionRequest()
	req.Budget = &BudgetLimits{MaxCalls: calls, MaxExecutions: executions, WallSeconds: 120}
	goal := PinRef{ID: 1, Version: 1}
	manifest := ManifestPin{ID: 1, Version: 1, Profile: "research-step", ResultProfile: "research-step"}
	specialist := ManifestPin{ID: 2, Version: 3, Profile: "research-step", ResultProfile: "research-step"}
	definition := PinRef{ID: 1, Version: 1}
	tool := ToolPin{
		Tool: MaterialReadTool, Version: commissionToolVersion,
		Program:       workflow.ArtifactBinding{Kind: "artifact", Role: "program", ID: 2, Version: 1, SHA256: workflow.SHA256("program")},
		ProtocolInput: workflow.ArtifactBinding{Kind: "artifact", Role: "protocol", ID: 3, Version: 1, SHA256: workflow.SHA256("protocol")},
	}
	return commissionSourcePlan(req, goal, manifest, specialist, definition, tool, archive, 4, calls, executions, 120), archive
}

func TestValidateSourceCommissionRequest(t *testing.T) {
	valid := sourceCommissionRequest()
	if err := validateCommissionRequest(valid); err != nil {
		t.Fatalf("a complete source commission request must validate: %v", err)
	}
	mixed := valid
	mixed.Materials = validCommissionRequest().Materials
	if err := validateCommissionRequest(mixed); err == nil {
		t.Fatal("source archive mixed with ordinary material inputs must be rejected")
	}
	noWorker := valid
	noWorker.SpecialistManifestID = 0
	if err := validateCommissionRequest(noWorker); err == nil {
		t.Fatal("a source commission without a worker manifest must be rejected")
	}
	withOriginals := valid
	withOriginals.IncludeOriginals = true
	if err := validateCommissionRequest(withOriginals); err == nil {
		t.Fatal("source archive with include_originals must be rejected")
	}
	withCheck := valid
	withCheck.LocalCheckRef = "check-1"
	if err := validateCommissionRequest(withCheck); err == nil {
		t.Fatal("source archive with a local check must be rejected")
	}
	workerOnMaterial := validCommissionRequest()
	workerOnMaterial.SpecialistManifestID = 2
	if err := validateCommissionRequest(workerOnMaterial); err == nil {
		t.Fatal("a material commission without an archive must reject a specialist selection")
	}
	badArchive := valid
	badArchive.SourceArchive = &CommissionSourceArchive{MaterialID: 7}
	if err := validateCommissionRequest(badArchive); err == nil {
		t.Fatal("an incomplete archive reference must be rejected")
	}
}

func TestSourceCommissionPlanUsesExistingContracts(t *testing.T) {
	plan, archive := sourceCommissionTestPlan(6, 3)
	if err := validatePlan(plan); err != nil {
		t.Fatalf("source commission plan must pass the shared plan validation: %v", err)
	}
	if !plan.isSourceCommission() {
		t.Fatal("source commission plan was not recognized")
	}
	if len(plan.Corpus) != 0 || plan.IncludeOriginals {
		t.Fatal("source commission must not create an ordinary corpus or send the archive as fixed originals")
	}
	if plan.DelegationContract != SpecialistDelegationContract || plan.ControlInputsContract != FixedControlInputsContract ||
		plan.QuestionSourcesContract != FixedSourceQuestionsContract {
		t.Fatal("source commission is missing a contract required by material-query admission")
	}
	if len(plan.Specialists) != 1 || plan.Specialists[0].Name != commissionSourceSpecialist ||
		plan.Specialists[0].ManifestID != 2 || plan.Specialists[0].MaxCalls != 4 || plan.Specialists[0].MaxExecutions != 3 {
		t.Fatalf("unexpected source specialist plan: %+v", plan.Specialists)
	}
	if len(plan.Tools) != 1 || plan.Tools[0].MaterialQuery == nil {
		t.Fatalf("source commission must expose one material-query control: %+v", plan.Tools)
	}
	query := plan.Tools[0].MaterialQuery
	if query.Contract != materialQueryContract || query.Archive != archive {
		t.Fatalf("source archive contract changed: %+v", query)
	}
	target := 0
	for _, input := range plan.Tools[0].Inputs {
		if input.Role == "target" {
			target++
			if input.ID != archive.ID || input.Version != archive.Version || input.SHA256 != archive.SHA256 {
				t.Fatalf("target placeholder must reference the selected archive: %+v", input)
			}
		}
	}
	if target != 1 {
		t.Fatalf("source commission must pin exactly one target input, got %d", target)
	}
	if plan.Specialists[0].Controls[0] != plan.Tools[0].Control {
		t.Fatal("the source worker must own the source-query control")
	}
}

func sourceTeamTestPlanWith(calls, executions int, req CommissionRequest,
	docs, static, dynamic ManifestPin) (Plan, workflow.ArtifactBinding, CommissionRequest) {
	archive := workflow.ArtifactBinding{Kind: "artifact", Role: "source_archive", ID: 11, Version: 2,
		SHA256: workflow.SHA256("source archive")}
	targetBytes, err := sourceTeamProbeTargetBytes(req.ProbeURL)
	if err != nil {
		panic(err)
	}
	targetArtifact := workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: 12, Version: 1,
		SHA256: workflow.SHA256(string(targetBytes))}
	goal := PinRef{ID: 1, Version: 1}
	manifest := ManifestPin{ID: 1, Version: 1, Profile: "research-step", ResultProfile: "research-step"}
	definition := PinRef{ID: 1, Version: 1}
	tool := ToolPin{
		Tool: MaterialReadTool, Version: commissionToolVersion,
		Program:       workflow.ArtifactBinding{Kind: "artifact", Role: "program", ID: 2, Version: 1, SHA256: workflow.SHA256("program")},
		ProtocolInput: workflow.ArtifactBinding{Kind: "artifact", Role: "protocol", ID: 3, Version: 1, SHA256: workflow.SHA256("protocol")},
	}
	probe := ToolPin{
		Tool: commissionSourceProbeTool, Version: commissionSourceProbeVersion,
		Program:       workflow.ArtifactBinding{Kind: "artifact", Role: "program", ID: 4, Version: 1, SHA256: workflow.SHA256("probe")},
		ProtocolInput: workflow.ArtifactBinding{Kind: "artifact", Role: "protocol", ID: 5, Version: 1, SHA256: workflow.SHA256("probe protocol")},
	}
	workers := commissionTeamWorkerPins{Docs: docs, Static: static, Dynamic: dynamic}
	return commissionSourceTeamPlan(req, goal, manifest, workers, definition, tool, archive, probe, targetArtifact,
		4, calls, executions, 120), archive, req
}

func sourceTeamTestPlan(calls, executions int) (Plan, workflow.ArtifactBinding, CommissionRequest) {
	req := sourceCommissionRequest()
	req.TeamMode = true
	req.ProbeURL = "http://127.0.0.1:8080/status"
	req.Budget = &BudgetLimits{MaxCalls: calls, MaxExecutions: executions, WallSeconds: 120}
	specialist := ManifestPin{ID: 2, Version: 3, Profile: "research-step", ResultProfile: "research-step"}
	return sourceTeamTestPlanWith(calls, executions, req, specialist, specialist, specialist)
}

func TestValidateSourceTeamCommissionRequest(t *testing.T) {
	req, _, valid := sourceTeamTestPlan(16, 6)
	_ = req
	if err := validateCommissionRequest(valid); err != nil {
		t.Fatalf("a complete team request must validate: %v", err)
	}
	withoutArchive := valid
	withoutArchive.SourceArchive = nil
	withoutArchive.Materials = validCommissionRequest().Materials
	if err := validateCommissionRequest(withoutArchive); err == nil {
		t.Fatal("team mode outside a source snapshot must be rejected")
	}
	withoutURL := valid
	withoutURL.ProbeURL = ""
	if err := validateCommissionRequest(withoutURL); err == nil {
		t.Fatal("team mode without a probe target must be rejected")
	}
	badURL := valid
	badURL.ProbeURL = "http://user:pass@example.test/status"
	if err := validateCommissionRequest(badURL); err == nil {
		t.Fatal("a probe URL with credentials must be rejected")
	}
	probeWithoutTeam := sourceCommissionRequest()
	probeWithoutTeam.ProbeURL = "http://127.0.0.1:8080/status"
	if err := validateCommissionRequest(probeWithoutTeam); err == nil {
		t.Fatal("a probe target outside team mode must be rejected")
	}
	for _, raw := range []string{"", "ftp://example.test/x", "http://user:pass@example.test/x", "http:///x"} {
		if _, err := sourceTeamProbeTargetBytes(raw); err == nil {
			t.Fatalf("invalid probe target %q was accepted", raw)
		}
	}
	payload, err := sourceTeamProbeTargetBytes("http://127.0.0.1:8080/status")
	if err != nil || !strings.Contains(string(payload), `"allow":["127.0.0.1:8080"]`) {
		t.Fatalf("probe target did not pin its host: %v %s", err, payload)
	}
}

func TestSourceTeamCommissionPlanUsesOneWorkerManifestForThreeRoles(t *testing.T) {
	plan, archive, req := sourceTeamTestPlan(16, 6)
	if err := validatePlan(plan); err != nil {
		t.Fatalf("source team plan must pass shared plan validation: %v", err)
	}
	if !plan.isSourceCommission() || !plan.isSourceTeamCommission() {
		t.Fatal("source team plan was not recognized")
	}
	if len(plan.Specialists) != 3 || len(plan.Tools) != 2 {
		t.Fatalf("unexpected team shape: %+v / %+v", plan.Specialists, plan.Tools)
	}
	if plan.CoordinatorControls == nil || len(*plan.CoordinatorControls) != 0 {
		t.Fatal("team mode must leave the coordinator with delegation but no ordinary tool controls")
	}
	for _, specialist := range plan.Specialists {
		if specialist.ManifestID != 2 || specialist.ManifestVersion != 3 || specialist.MaxCalls != 10 ||
			specialist.MaxExecutions != 6 {
			t.Fatalf("unexpected team specialist: %+v", specialist)
		}
	}
	controls := map[string]bool{}
	for _, specialist := range plan.Specialists {
		controls[strings.Join(specialist.Controls, ",")] = true
	}
	if !controls[commissionSourceControl] || !controls[commissionSourceProbeControl] {
		t.Fatalf("team roles must own their scoped controls: %+v", controls)
	}
	if query := plan.sourceQuery(); query == nil || query.Archive != archive {
		t.Fatal("team plan lost its source archive contract")
	}
	target, ok := plan.sourceProbeTarget()
	if !ok || target.Role != "target" {
		t.Fatal("team plan did not pin the probe target")
	}
	bytes, err := sourceTeamProbeTargetBytes(req.ProbeURL)
	if err != nil || target.SHA256 != workflow.SHA256(string(bytes)) {
		t.Fatal("team probe target digest does not match the requested URL")
	}
	selected := commissionSelection{archive: &archive, bodies: map[int64]string{}}
	if !selected.sameInputs(req, plan) {
		t.Fatal("unchanged source team replay was rejected")
	}
	changed := req
	changed.ProbeURL = "http://127.0.0.1:8081/status"
	if selected.sameInputs(changed, plan) {
		t.Fatal("a changed probe target must not replay the prior plan")
	}
	nonTeam := req
	nonTeam.TeamMode = false
	if selected.sameInputs(nonTeam, plan) {
		t.Fatal("a single-worker request must not replay a team plan")
	}
}

func TestSourceTeamCommissionPlanUsesIndependentRoleManifests(t *testing.T) {
	req := sourceCommissionRequest()
	req.TeamMode = true
	req.ProbeURL = "http://127.0.0.1:8080/status"
	req.Budget = &BudgetLimits{MaxCalls: 16, MaxExecutions: 6, WallSeconds: 120}
	req.TeamWorkers = &CommissionTeamWorkers{DocsLogic: 2, SourceStatic: 3, DynamicHTTP: 4}
	docs := ManifestPin{ID: 2, Version: 3, Profile: "research-step", ResultProfile: "research-step"}
	static := ManifestPin{ID: 3, Version: 4, Profile: "research-step", ResultProfile: "research-step"}
	dynamic := ManifestPin{ID: 4, Version: 5, Profile: "research-step", ResultProfile: "research-step"}
	plan, archive, req := sourceTeamTestPlanWith(16, 6, req, docs, static, dynamic)
	if err := validatePlan(plan); err != nil {
		t.Fatalf("per-role team plan must pass shared plan validation: %v", err)
	}
	want := map[string]ManifestPin{
		commissionSourceTeamDocs:    docs,
		commissionSourceTeamStatic:  static,
		commissionSourceTeamDynamic: dynamic,
	}
	for _, specialist := range plan.Specialists {
		pin, ok := want[specialist.Name]
		if !ok || specialist.ManifestID != pin.ID || specialist.ManifestVersion != pin.Version {
			t.Fatalf("role %s did not pin its independent manifest: %+v", specialist.Name, specialist)
		}
	}
	selected := commissionSelection{archive: &archive, bodies: map[int64]string{}}
	if !selected.sameInputs(req, plan) {
		t.Fatal("unchanged per-role team replay was rejected")
	}
	tw := *req.TeamWorkers
	tw.SourceStatic = 4
	changed := req
	changed.TeamWorkers = &tw
	if selected.sameInputs(changed, plan) {
		t.Fatal("a changed role manifest must not replay the prior plan")
	}
	partial := req
	partial.TeamWorkers = &CommissionTeamWorkers{SourceStatic: 4}
	gotDocs, gotStatic, gotDynamic := partial.teamWorkerIDs()
	if gotDocs != 2 || gotStatic != 4 || gotDynamic != 2 {
		t.Fatalf("unassigned team roles must fall back to the ordinary source worker: %d/%d/%d",
			gotDocs, gotStatic, gotDynamic)
	}
	invalid := req
	invalid.TeamWorkers = &CommissionTeamWorkers{DocsLogic: -1}
	if err := validateCommissionRequest(invalid); err == nil {
		t.Fatal("a negative team worker manifest id must be rejected")
	}
	nonTeam := req
	nonTeam.TeamMode = false
	if err := validateCommissionRequest(nonTeam); err == nil {
		t.Fatal("team worker manifests outside team mode must be rejected")
	}
}

func TestSourceCommissionReplayComparesArchiveAndWorker(t *testing.T) {
	plan, archive := sourceCommissionTestPlan(6, 3)
	req := sourceCommissionRequest()
	selected := commissionSelection{archive: &archive, bodies: map[int64]string{}}
	if !selected.sameInputs(req, plan) {
		t.Fatal("unchanged source commission replay was rejected")
	}
	otherVersion := *selected.archive
	otherVersion.Version++
	changedEdition := commissionSelection{archive: &otherVersion, bodies: map[int64]string{}}
	if changedEdition.sameInputs(req, plan) {
		t.Fatal("a changed source archive version must not replay the prior plan")
	}
	otherWorker := req
	otherWorker.SpecialistManifestID = 3
	if selected.sameInputs(otherWorker, plan) {
		t.Fatal("a changed source worker manifest must not replay the prior plan")
	}
	materialReq := validCommissionRequest()
	if selected.sameInputs(materialReq, plan) {
		t.Fatal("a material request must not replay a source plan")
	}
}
