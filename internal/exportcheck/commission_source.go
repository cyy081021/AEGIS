package exportcheck

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

const (
	commissionSourceControl      = "read_source"
	commissionSourceSpecialist   = "source_review"
	commissionSourceCallsCap     = 10
	commissionSourceExecCap      = 10
	commissionSourceTeamDocs     = "docs_logic"
	commissionSourceTeamStatic   = "source_static"
	commissionSourceTeamDynamic  = "dynamic_http"
	commissionSourceTeamVerifier = "independent_verifier"
	commissionSourceStaticMicro  = "static_micro"
	commissionSourceDynamicMicro = "dynamic_micro"
	commissionSourceProbeControl = "probe"
	commissionSourceProbeTool    = "http-probe"
	commissionSourceProbeVersion = "probe@1"
	commissionSourceProbeName    = "source-team-probe-target"
)

// CommissionSourceArchive names one immutable ZIP attachment selected as the
// complete source snapshot. It is a selector, not content or a host path.
type CommissionSourceArchive struct {
	MaterialID int64 `json:"material_id"`
	ArtifactID int64 `json:"artifact_id"`
	Version    int64 `json:"version"`
}

// teamWorkerIDs resolves the optional per-role manifests with the ordinary
// source worker as fallback. Its zero values are never pinned.
func (r CommissionRequest) teamWorkerIDs() (docs, static, dynamic int64) {
	docs, static, dynamic = r.SpecialistManifestID, r.SpecialistManifestID, r.SpecialistManifestID
	if r.TeamWorkers == nil {
		return docs, static, dynamic
	}
	if r.TeamWorkers.DocsLogic > 0 {
		docs = r.TeamWorkers.DocsLogic
	}
	if r.TeamWorkers.SourceStatic > 0 {
		static = r.TeamWorkers.SourceStatic
	}
	if r.TeamWorkers.DynamicHTTP > 0 {
		dynamic = r.TeamWorkers.DynamicHTTP
	}
	return docs, static, dynamic
}

type commissionTeamWorkerPins struct {
	Docs         ManifestPin
	Static       ManifestPin
	Dynamic      ManifestPin
	Verifier     *ManifestPin
	StaticMicro  *ManifestPin
	DynamicMicro *ManifestPin
}

// readCommissionTeamWorkerManifests pins and authorizes each distinct team
// role manifest. The caller has already resolved and authorized the fallback
// specialist; shared IDs reuse it.
func readCommissionTeamWorkerManifests(ctx context.Context, tx *sql.Tx, project int64,
	main ManifestPin, fallback ManifestPin, req CommissionRequest) (commissionTeamWorkerPins, error) {
	docsID, staticID, dynamicID := req.teamWorkerIDs()
	cache := map[int64]ManifestPin{fallback.ID: fallback}
	resolve := func(id int64) (ManifestPin, error) {
		if pin, ok := cache[id]; ok {
			return pin, nil
		}
		if id == main.ID {
			return ManifestPin{}, platform.Reason(platform.ErrInvalid, "source_worker_manifest_same")
		}
		read, err := readManifestPin(ctx, tx, project, id)
		if err != nil {
			return ManifestPin{}, err
		}
		allowed, err := commissionCapabilityAllowed(ctx, tx, project, read.Capability)
		if err != nil {
			return ManifestPin{}, err
		}
		if !allowed {
			return ManifestPin{}, blockerError(blockCapabilityGrant)
		}
		cache[id] = read
		return read, nil
	}
	docsPin, err := resolve(docsID)
	if err != nil {
		return commissionTeamWorkerPins{}, err
	}
	staticPin, err := resolve(staticID)
	if err != nil {
		return commissionTeamWorkerPins{}, err
	}
	dynamicPin, err := resolve(dynamicID)
	if err != nil {
		return commissionTeamWorkerPins{}, err
	}
	out := commissionTeamWorkerPins{Docs: docsPin, Static: staticPin, Dynamic: dynamicPin}
	if req.TeamWorkers != nil {
		if req.TeamWorkers.Verifier > 0 {
			p, err := resolve(req.TeamWorkers.Verifier)
			if err != nil {
				return commissionTeamWorkerPins{}, err
			}
			out.Verifier = &p
		}
		if req.TeamWorkers.StaticMicro > 0 {
			p, err := resolve(req.TeamWorkers.StaticMicro)
			if err != nil {
				return commissionTeamWorkerPins{}, err
			}
			out.StaticMicro = &p
		}
		if req.TeamWorkers.DynamicMicro > 0 {
			p, err := resolve(req.TeamWorkers.DynamicMicro)
			if err != nil {
				return commissionTeamWorkerPins{}, err
			}
			out.DynamicMicro = &p
		}
	}
	return out, nil
}

// loadCommissionSourceArchive resolves the selected attachment through the
// same versioned blob and archive rules used by material-query admission. The
// archive is read, never extracted.
func (s *Service) loadCommissionSourceArchive(ctx context.Context, tx *sql.Tx, project int64, ref CommissionSourceArchive) (workflow.ArtifactBinding, error) {
	if ref.MaterialID <= 0 || ref.ArtifactID <= 0 || ref.Version <= 0 {
		return workflow.ArtifactBinding{}, platform.ErrInvalid
	}
	var material, artifactID, version, size int64
	var sha string
	err := tx.QueryRowContext(ctx, `SELECT a.material_id, a.id, v.version, encode(v.sha256,'hex'),
		coalesce(b.byte_length, octet_length(v.content))
		FROM artifacts a JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
		LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
		WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, ref.ArtifactID, ref.Version).
		Scan(&material, &artifactID, &version, &sha, &size)
	if errors.Is(err, sql.ErrNoRows) {
		return workflow.ArtifactBinding{}, platform.Reason(platform.ErrInvalid, "source_archive_not_found")
	}
	if err != nil {
		return workflow.ArtifactBinding{}, err
	}
	if material != ref.MaterialID || artifactID != ref.ArtifactID || version != ref.Version {
		return workflow.ArtifactBinding{}, platform.Reason(platform.ErrInvalid, "source_archive_not_found")
	}
	if size > materialQueryArchiveLimit {
		return workflow.ArtifactBinding{}, platform.Reason(platform.ErrInvalid, "source_archive_too_large")
	}
	var raw bytes.Buffer
	meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, project, ref.ArtifactID, ref.Version, &raw)
	if err != nil {
		return workflow.ArtifactBinding{}, err
	}
	if meta.SHA256 != sha || int64(raw.Len()) != size || workflow.SHA256(raw.String()) != sha {
		return workflow.ArtifactBinding{}, platform.ErrConflict
	}
	// A successful list query validates the archive's entry bounds and the
	// same path-safety rules every later list/search/read will enforce.
	if _, err = querySourceArchive(ctx, raw.Bytes(), sha, materialQueryArgs{Op: "list"}); err != nil {
		return workflow.ArtifactBinding{}, platform.Reason(platform.ErrInvalid, "source_archive_invalid")
	}
	return workflow.ArtifactBinding{Kind: "artifact", Role: "source_archive", ID: ref.ArtifactID,
		Version: ref.Version, SHA256: sha}, nil
}

// sourceTeamProbeTargetBytes builds the fixed http-probe target descriptor.
// The user's explicit URL is the only target; the allow list is its exact
// host and port after applying the URL's default port.
func sourceTeamProbeTargetBytes(raw string) ([]byte, error) {
	target := strings.TrimSpace(raw)
	if target == "" || len(target) > 1024 || strings.ContainsAny(target, "\r\n\t") {
		return nil, platform.Reason(platform.ErrInvalid, "source_team_probe_url_invalid")
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || parsed.Opaque != "" || parsed.User != nil {
		return nil, platform.Reason(platform.ErrInvalid, "source_team_probe_url_invalid")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, platform.Reason(platform.ErrInvalid, "source_team_probe_url_invalid")
	}
	port := parsed.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	hostname := strings.ToLower(parsed.Hostname())
	if hostname == "" {
		return nil, platform.Reason(platform.ErrInvalid, "source_team_probe_url_invalid")
	}
	payload, err := json.Marshal(struct {
		URL                  string   `json:"url"`
		Method               string   `json:"method"`
		TimeoutMS            int      `json:"timeout_ms"`
		Allow                []string `json:"allow"`
		ResponseBodyContract string   `json:"response_body_contract"`
	}{target, "GET", 2000, []string{net.JoinHostPort(hostname, port)}, "http-response-body@1"})
	if err != nil || len(payload) > 4096 {
		return nil, platform.Reason(platform.ErrInvalid, "source_team_probe_url_invalid")
	}
	return payload, nil
}

// ensureCommissionProbeTarget pins the URL under the commission's brief
// material. A retry of the same request reuses the identical version; a
// changed URL under the same request key is an idempotency conflict.
func (s *Service) ensureCommissionProbeTarget(ctx context.Context, tx *sql.Tx, project, material int64, raw string) (workflow.ArtifactBinding, error) {
	payload, err := sourceTeamProbeTargetBytes(raw)
	if err != nil {
		return workflow.ArtifactBinding{}, err
	}
	digest := workflow.SHA256(string(payload))
	var id, version int64
	var sha string
	err = tx.QueryRowContext(ctx, `SELECT a.id, v.version, encode(v.sha256,'hex')
		FROM artifacts a JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
		WHERE a.project_id=$1 AND a.material_id=$2 AND a.name=$3
		ORDER BY v.version DESC LIMIT 1`, project, material, commissionSourceProbeName).Scan(&id, &version, &sha)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		meta, createErr := artifact.CreateTx(ctx, tx, project, material, commissionSourceProbeName, "http-target.json", payload)
		if createErr != nil {
			return workflow.ArtifactBinding{}, createErr
		}
		return workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: meta.ID, Version: meta.Version, SHA256: meta.SHA256}, nil
	case err != nil:
		return workflow.ArtifactBinding{}, err
	case sha != digest:
		return workflow.ArtifactBinding{}, platform.Reason(platform.ErrConflict, "idempotency_conflict")
	default:
		return workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: id, Version: version, SHA256: sha}, nil
	}
}

func (p Plan) sourceQuery() *MaterialQueryContract {
	for _, tool := range p.Tools {
		if tool.Control == commissionSourceControl && tool.Tool == MaterialReadTool && tool.MaterialQuery != nil &&
			tool.MaterialQuery.Contract == materialQueryContract && tool.MaterialQuery.Archive.Role == "source_archive" {
			return tool.MaterialQuery
		}
	}
	return nil
}

func (p Plan) isSourceCommission() bool {
	if p.resultProfile() != agentruntime.ResearchStep || len(p.Corpus) != 0 || p.IncludeOriginals ||
		p.DelegationContract != SpecialistDelegationContract || len(p.Specialists) == 0 || p.sourceQuery() == nil {
		return false
	}
	for _, tool := range p.Tools {
		switch tool.Control {
		case commissionSourceControl:
			if tool.Tool != MaterialReadTool || tool.MaterialQuery == nil ||
				tool.MaterialQuery.Contract != materialQueryContract ||
				tool.MaterialQuery.Archive.Role != "source_archive" || tool.ResponseInput != nil {
				return false
			}
		case commissionSourceProbeControl:
			if tool.Tool != commissionSourceProbeTool || tool.Version != commissionSourceProbeVersion ||
				tool.MaterialQuery != nil || tool.ResponseInput != nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (p Plan) sourceProbeTarget() (workflow.ArtifactBinding, bool) {
	for _, tool := range p.Tools {
		if tool.Control != commissionSourceProbeControl {
			continue
		}
		for _, input := range tool.Inputs {
			if input.Role == "target" {
				return input, true
			}
		}
	}
	return workflow.ArtifactBinding{}, false
}

func (p Plan) isSourceTeamCommission() bool {
	if !p.isSourceCommission() || len(p.Specialists) != 3 || p.CoordinatorControls == nil ||
		len(*p.CoordinatorControls) != 0 {
		return false
	}
	probe := false
	for _, tool := range p.Tools {
		if tool.Control == commissionSourceProbeControl {
			probe = true
		}
	}
	return probe
}

// commissionSourcePlan reuses the ordinary commission's goal, manifest,
// definition, tool pin and snapshot, then exposes the pinned archive through
// the existing material-query contract. The query contract requires a
// specialist-capable plan, so the selected worker manifest is pinned here.
func commissionSourcePlan(req CommissionRequest, goal PinRef, manifest ManifestPin, specialist ManifestPin,
	definition PinRef, tool ToolPin, archive workflow.ArtifactBinding, snapshot int64,
	calls, executions, wall int) Plan {
	target := archive
	target.Role = "target"
	source := archive
	source.Role = "source_archive"
	workerCalls := min(commissionSourceCallsCap, calls-2)
	if workerCalls < 1 {
		workerCalls = 1
	}
	workerExecutions := min(commissionSourceExecCap, executions)
	return Plan{
		RequestKey:        req.RequestKey,
		Purpose:           strings.TrimSpace(req.Goal),
		GoalID:            goal.ID,
		GoalVersion:       goal.Version,
		ManifestID:        manifest.ID,
		ManifestVersion:   manifest.Version,
		DefinitionID:      definition.ID,
		DefinitionVersion: definition.Version,
		InitialSnapshotID: snapshot,
		Tools: []ToolPlan{{
			Control: commissionSourceControl,
			Tool:    MaterialReadTool,
			Version: commissionToolVersion,
			Inputs:  []workflow.ArtifactBinding{tool.Program, tool.ProtocolInput, target},
			MaterialQuery: &MaterialQueryContract{
				Contract: materialQueryContract,
				Archive:  source,
			},
		}},
		ResultProfile:           agentruntime.ResearchStep,
		FindingsContract:        FindingAssessmentContractV2,
		Budget:                  req.Budget,
		CostBudget:              req.CostBudget,
		ContextEvidence:         contextmanager.ExperimentEvidenceContract,
		ContextPresentation:     contextmanager.CompactResearchPresentation,
		MaxCalls:                calls,
		MaxExecutions:           executions,
		WallSeconds:             wall,
		ControlInputsContract:   FixedControlInputsContract,
		DelegationContract:      SpecialistDelegationContract,
		QuestionSourcesContract: FixedSourceQuestionsContract,
		ResearchStateVersion:    3,
		CorrectionContract:      CorrectionContract,
		Mission:                 req.Mission,
		Specialists: []SpecialistPlan{{
			Name:            commissionSourceSpecialist,
			Description:     "Source snapshot specialist: investigates assigned questions by reading the pinned archive through material-read and returns exact source observations, counterevidence and limits.",
			ManifestID:      specialist.ID,
			ManifestVersion: specialist.Version,
			Controls:        []string{commissionSourceControl},
			MaxCalls:        workerCalls,
			MaxExecutions:   workerExecutions,
		}},
	}
}

// commissionSourceTeamPlan uses the same pinned source archive plus a
// user-authorized HTTP GET target and the already registered http-probe tool.
// The selected Worker manifest is shared by the three roles; their tool
// subsets and descriptions distinguish documentation, static source and
// dynamic observation work. The coordinator has no tool controls and must
// delegate.
func commissionSourceTeamPlan(req CommissionRequest, goal PinRef, manifest ManifestPin,
	workers commissionTeamWorkerPins, definition PinRef, tool ToolPin, archive workflow.ArtifactBinding,
	probe ToolPin, probeTarget workflow.ArtifactBinding, snapshot int64, calls, executions, wall int) Plan {
	target := archive
	target.Role = "target"
	source := archive
	source.Role = "source_archive"
	workerCalls := min(commissionSourceCallsCap, calls-2)
	if workerCalls < 1 {
		workerCalls = 1
	}
	workerExecutions := min(commissionSourceExecCap, executions)
	coordinatorControls := []string{}
	worker := func(pin ManifestPin, name, description string, controls []string) SpecialistPlan {
		return SpecialistPlan{Name: name, Description: description, ManifestID: pin.ID,
			ManifestVersion: pin.Version, Controls: controls, MaxCalls: workerCalls,
			MaxExecutions: workerExecutions}
	}
	specialists := []SpecialistPlan{
		worker(workers.Docs, commissionSourceTeamDocs,
			"Documentation and logic specialist: reads the pinned source snapshot for documentation, versions and stated policies, compares them with observed evidence and returns citations and limits.",
			[]string{commissionSourceControl}),
		worker(workers.Static, commissionSourceTeamStatic,
			"Static source specialist: reads the pinned source snapshot to locate mechanisms, guards and call paths for the assigned question; static evidence does not prove runtime behavior.",
			[]string{commissionSourceControl}),
		worker(workers.Dynamic, commissionSourceTeamDynamic,
			"Dynamic HTTP specialist: runs the one authorized GET probe target and reports actual status, body and errors. Probe results are observations, not by themselves a vulnerability judgment.",
			[]string{commissionSourceProbeControl}),
	}
	if workers.Verifier != nil {
		specialists = append(specialists, worker(*workers.Verifier, commissionSourceTeamVerifier,
			"Independent adversarial verifier: re-checks recorded findings against source guards and live negative controls, then issues confirmed/downgraded/refuted verdicts via verify_finding.",
			[]string{commissionSourceControl, commissionSourceProbeControl}))
	}
	plan := Plan{
		RequestKey:        req.RequestKey,
		Purpose:           strings.TrimSpace(req.Goal),
		GoalID:            goal.ID,
		GoalVersion:       goal.Version,
		ManifestID:        manifest.ID,
		ManifestVersion:   manifest.Version,
		DefinitionID:      definition.ID,
		DefinitionVersion: definition.Version,
		InitialSnapshotID: snapshot,
		Tools: []ToolPlan{
			{
				Control: commissionSourceControl,
				Tool:    MaterialReadTool,
				Version: commissionToolVersion,
				Inputs:  []workflow.ArtifactBinding{tool.Program, tool.ProtocolInput, target},
				MaterialQuery: &MaterialQueryContract{
					Contract: materialQueryContract,
					Archive:  source,
				},
			},
			{
				Control: commissionSourceProbeControl,
				Tool:    commissionSourceProbeTool,
				Version: commissionSourceProbeVersion,
				Inputs:  []workflow.ArtifactBinding{probe.Program, probe.ProtocolInput, probeTarget},
			},
		},
		CoordinatorControls:     &coordinatorControls,
		ResultProfile:           agentruntime.ResearchStep,
		FindingsContract:        FindingAssessmentContractV2,
		Budget:                  req.Budget,
		CostBudget:              req.CostBudget,
		ContextEvidence:         contextmanager.ExperimentEvidenceContract,
		ContextPresentation:     contextmanager.CompactResearchPresentation,
		MaxCalls:                calls,
		MaxExecutions:           executions,
		WallSeconds:             wall,
		ControlInputsContract:   FixedControlInputsContract,
		DelegationContract:      SpecialistDelegationContract,
		QuestionSourcesContract: FixedSourceQuestionsContract,
		ResearchStateVersion:    3,
		CorrectionContract:      CorrectionContract,
		Mission:                 req.Mission,
		Specialists:             specialists,
	}
	if req.ParallelMode {
		conc := req.MaxConcurrent
		if conc <= 0 {
			conc = MaxConcurrentDelegations
		}
		if conc > MaxConcurrentDelegations {
			conc = MaxConcurrentDelegations
		}
		plan.ParallelDelegationContract = ParallelDelegationContract
		plan.MaxConcurrentDelegations = conc
		microCalls := min(4, workerCalls)
		microExecs := min(3, workerExecutions)
		if workers.StaticMicro != nil {
			plan.Specialists[1].AllowSubDelegation = true
			plan.Specialists[1].SubSpecialists = []string{commissionSourceStaticMicro}
			plan.Specialists[1].MaxConcurrent = min(3, conc)
			plan.Specialists = append(plan.Specialists, SpecialistPlan{
				Name: commissionSourceStaticMicro, Description: "Narrow Depth-2 static micro-worker for single-slice read_source evidence.",
				ManifestID: workers.StaticMicro.ID, ManifestVersion: workers.StaticMicro.Version,
				Controls: []string{commissionSourceControl}, MaxCalls: microCalls, MaxExecutions: microExecs,
			})
		}
		if workers.DynamicMicro != nil {
			plan.Specialists[2].AllowSubDelegation = true
			plan.Specialists[2].SubSpecialists = []string{commissionSourceDynamicMicro}
			plan.Specialists[2].MaxConcurrent = min(3, conc)
			plan.Specialists = append(plan.Specialists, SpecialistPlan{
				Name: commissionSourceDynamicMicro, Description: "Narrow Depth-2 dynamic HTTP micro-worker for single-endpoint verification.",
				ManifestID: workers.DynamicMicro.ID, ManifestVersion: workers.DynamicMicro.Version,
				Controls: []string{commissionSourceProbeControl}, MaxCalls: microCalls, MaxExecutions: microExecs,
			})
		}
	}
	return plan
}
