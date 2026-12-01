package research

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	agentFindingAssessmentMaxBytes = 64 << 10
	agentFindingEvidenceMax        = 100
)

// AgentFindingEvidence binds one existing observation/evidence link to the
// observation version it identifies. The caller resolves this from the actual
// question ledger; this helper independently checks the project-scoped rows.
type AgentFindingEvidence struct {
	ObservationID      int64 `json:"observation_id"`
	ObservationVersion int64 `json:"observation_version"`
	LinkID             int64 `json:"link_id"`
}

// AgentFindingRecord is the stable identity returned by a successful write or
// an idempotent replay. Private run and invocation identities are deliberately
// not returned or stored in the public assessment document.
type AgentFindingRecord struct {
	FindingID          int64  `json:"finding_id"`
	ConclusionID       int64  `json:"conclusion_id"`
	ConclusionVersion  int64  `json:"conclusion_version"`
	FindingRevision    int64  `json:"finding_revision,omitempty"`
	ArtifactID         int64  `json:"artifact_id"`
	ArtifactVersion    int64  `json:"artifact_version"`
	AssessmentSHA256   string `json:"assessment_sha256"`
	EvidenceSetVersion int64  `json:"evidence_set_version"`
}

// RecordAgentFindingTx creates one candidate Finding from a successful agent
// assessment. The artifact, conclusion node, Finding, support edges, evidence
// set, and audit records all belong to tx. The caller owns tx and must roll it
// back on any returned error.
//
// Replays are keyed by a one-way hash of project, actor, run and invocation.
// Identical content and evidence return the original record; conflicting input
// for that identity fails closed. This function never reviews or accepts a
// Finding.
func RecordAgentFindingTx(ctx context.Context, tx *sql.Tx, project, goalID, goalVersion, runID, invocationID int64,
	assessmentJSON []byte, title string, links []AgentFindingEvidence) (AgentFindingRecord, error) {
	if tx == nil || project <= 0 || goalID <= 0 || goalVersion <= 0 || runID <= 0 || invocationID <= 0 {
		return AgentFindingRecord{}, platform.ErrInvalid
	}
	assessmentSHA, err := validateAgentFindingInput(assessmentJSON, title, links)
	if err != nil {
		return AgentFindingRecord{}, err
	}
	actor := platform.Actor(ctx)
	if strings.TrimSpace(actor) == "" {
		return AgentFindingRecord{}, platform.ErrForbidden
	}
	if err := platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return AgentFindingRecord{}, err
	}
	materialID, err := validateAgentFindingGoal(ctx, tx, project, goalID, goalVersion)
	if err != nil {
		return AgentFindingRecord{}, err
	}
	if err := validateAgentFindingLinks(ctx, tx, project, links); err != nil {
		return AgentFindingRecord{}, err
	}

	key := agentFindingNodeKey(project, actor, runID, invocationID)
	// Serialize retries before checking for an existing node so a concurrent
	// duplicate cannot create an unused artifact ahead of the unique node key.
	lockKey := "aegis:agent-finding:" + strconv.FormatInt(project, 10) + ":" + key
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lockKey); err != nil {
		return AgentFindingRecord{}, err
	}
	if existing, found, err := readAgentFindingReplay(ctx, tx, project, goalID, goalVersion, materialID, key, assessmentJSON, assessmentSHA, title, links); err != nil {
		return AgentFindingRecord{}, err
	} else if found {
		return existing, nil
	}

	var existingKey bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM graph_nodes WHERE project_id=$1 AND graph='exploration' AND kind='conclusion' AND node_key=$2)`, project, key).Scan(&existingKey); err != nil {
		return AgentFindingRecord{}, err
	}
	if existingKey {
		return AgentFindingRecord{}, platform.ErrConflict
	}

	assessment := append([]byte(nil), assessmentJSON...)
	meta, err := artifact.RecordOutputTx(ctx, tx, project, materialID, "agent-finding-assessment", assessment)
	if err != nil {
		return AgentFindingRecord{}, err
	}
	if err := platform.Audit(ctx, tx, project, "artifact.create", meta.ID); err != nil {
		return AgentFindingRecord{}, err
	}

	var conclusionID int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO graph_nodes(project_id,graph,kind,node_key)
		VALUES($1,'exploration','conclusion',$2) RETURNING id`, project, key).Scan(&conclusionID); err != nil {
		return AgentFindingRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
		VALUES($1,$2,1,'exploration',$3,$4,$5)`, project, conclusionID, strings.TrimSpace(title), meta.ID, meta.Version); err != nil {
		return AgentFindingRecord{}, err
	}
	if err := platform.Audit(ctx, tx, project, "graph.node.create", conclusionID); err != nil {
		return AgentFindingRecord{}, err
	}

	var findingID int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO findings(project_id,goal_id,goal_version,conclusion_id,conclusion_version)
		VALUES($1,$2,$3,$4,1) RETURNING id`, project, goalID, goalVersion, conclusionID).Scan(&findingID); err != nil {
		return AgentFindingRecord{}, err
	}
	if err := platform.Audit(ctx, tx, project, "finding.create", findingID); err != nil {
		return AgentFindingRecord{}, err
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO finding_evidence_sets(project_id,finding_id,version,created_by) VALUES($1,$2,1,$3)`, project, findingID, actor); err != nil {
		return AgentFindingRecord{}, err
	}
	for _, link := range links {
		edgeID, err := ensureAgentFindingSupportEdge(ctx, tx, project, link.ObservationID, link.ObservationVersion, conclusionID)
		if err != nil {
			return AgentFindingRecord{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO finding_evidence_set_items(project_id,finding_id,version,link_id,edge_id) VALUES($1,$2,1,$3,$4)`, project, findingID, link.LinkID, edgeID); err != nil {
			return AgentFindingRecord{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE findings SET evidence_set_version=1 WHERE project_id=$1 AND id=$2`, project, findingID); err != nil {
		return AgentFindingRecord{}, err
	}
	if err := platform.Audit(ctx, tx, project, "finding.evidence_set.propose", findingID); err != nil {
		return AgentFindingRecord{}, err
	}

	return AgentFindingRecord{
		FindingID: findingID, ConclusionID: conclusionID, ConclusionVersion: 1, FindingRevision: 1,
		ArtifactID: meta.ID, ArtifactVersion: meta.Version,
		AssessmentSHA256: assessmentSHA, EvidenceSetVersion: 1,
	}, nil
}

func validateAgentFindingInput(assessmentJSON []byte, title string, links []AgentFindingEvidence) (string, error) {
	if len(assessmentJSON) == 0 || len(assessmentJSON) > agentFindingAssessmentMaxBytes || !json.Valid(assessmentJSON) ||
		!validAgentFindingTitle(title) || len(links) == 0 || len(links) > agentFindingEvidenceMax {
		return "", platform.ErrInvalid
	}
	var assessment map[string]json.RawMessage
	if err := json.Unmarshal(assessmentJSON, &assessment); err != nil || assessment == nil {
		return "", platform.ErrInvalid
	}
	if containsPrivateAgentFindingKey(assessment) {
		return "", platform.ErrInvalid
	}
	seen := make(map[int64]bool, len(links))
	for _, link := range links {
		if link.ObservationID <= 0 || link.ObservationVersion <= 0 || link.LinkID <= 0 || seen[link.LinkID] {
			return "", platform.ErrInvalid
		}
		seen[link.LinkID] = true
	}
	hash := sha256.Sum256(assessmentJSON)
	return hex.EncodeToString(hash[:]), nil
}

func validAgentFindingTitle(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" || !utf8.ValidString(trimmed) || len([]rune(trimmed)) > 1000 {
		return false
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func containsPrivateAgentFindingKey(fields map[string]json.RawMessage) bool {
	for key, raw := range fields {
		normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
		if strings.Contains(normalized, "invocationid") || strings.Contains(normalized, "conversationid") {
			return true
		}
		var nested map[string]json.RawMessage
		if len(raw) > 0 && raw[0] == '{' && json.Unmarshal(raw, &nested) == nil && containsPrivateAgentFindingKey(nested) {
			return true
		}
		var array []json.RawMessage
		if len(raw) > 0 && raw[0] == '[' && json.Unmarshal(raw, &array) == nil {
			for _, item := range array {
				var child map[string]json.RawMessage
				if len(item) > 0 && item[0] == '{' && json.Unmarshal(item, &child) == nil && containsPrivateAgentFindingKey(child) {
					return true
				}
			}
		}
	}
	return false
}

func agentFindingNodeKey(project int64, actor string, runID, invocationID int64) string {
	identity := strconv.FormatInt(project, 10) + "\x00" + actor + "\x00" + strconv.FormatInt(runID, 10) + "\x00" + strconv.FormatInt(invocationID, 10)
	hash := sha256.Sum256([]byte(identity))
	return "agent-finding/" + hex.EncodeToString(hash[:])
}

func validateAgentFindingGoal(ctx context.Context, tx *sql.Tx, project, goalID, goalVersion int64) (int64, error) {
	var materialID, version int64
	err := tx.QueryRowContext(ctx, `SELECT a.material_id,v.version FROM graph_nodes n
		JOIN graph_node_versions v ON (v.project_id,v.node_id,v.graph)=(n.project_id,n.id,n.graph)
		JOIN artifacts a ON (a.project_id,a.id)=(v.project_id,v.artifact_id)
		WHERE n.project_id=$1 AND n.id=$2 AND n.graph='exploration' AND n.kind='goal'
		AND n.archived_at IS NULL AND v.version=$3 FOR SHARE OF n`, project, goalID, goalVersion).Scan(&materialID, &version)
	if err == sql.ErrNoRows || (err == nil && version != goalVersion) {
		return 0, platform.ErrInvalid
	}
	return materialID, err
}

func validateAgentFindingLinks(ctx context.Context, tx *sql.Tx, project int64, links []AgentFindingEvidence) error {
	for _, link := range links {
		var valid int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM observation_evidence l
			JOIN graph_nodes n ON (n.project_id,n.id)=(l.project_id,l.observation_id)
			JOIN graph_node_versions v ON (v.project_id,v.node_id,v.version)=(l.project_id,l.observation_id,l.observation_version)
			WHERE l.project_id=$1 AND l.id=$2 AND l.observation_id=$3 AND l.observation_version=$4
			AND n.graph='exploration' AND n.kind='observation' AND n.archived_at IS NULL AND v.graph='exploration'
			FOR SHARE OF n`,
			project, link.LinkID, link.ObservationID, link.ObservationVersion).Scan(&valid)
		if err == sql.ErrNoRows {
			return platform.ErrInvalid
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func ensureAgentFindingSupportEdge(ctx context.Context, tx *sql.Tx, project, observationID, observationVersion, conclusionID int64) (int64, error) {
	var edgeID int64
	err := tx.QueryRowContext(ctx, `INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind)
		VALUES($1,'exploration',$2,$3,$4,1,'supports')
		ON CONFLICT(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind)
		DO NOTHING RETURNING id`, project, observationID, observationVersion, conclusionID).Scan(&edgeID)
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `SELECT id FROM graph_edges WHERE project_id=$1 AND graph='exploration'
			AND from_node_id=$2 AND from_version=$3 AND to_node_id=$4 AND to_version=1 AND kind='supports'`,
			project, observationID, observationVersion, conclusionID).Scan(&edgeID)
	}
	if err != nil {
		return 0, err
	}
	return edgeID, nil
}

func readAgentFindingReplay(ctx context.Context, tx *sql.Tx, project, goalID, goalVersion, expectedMaterialID int64, nodeKey string,
	assessmentJSON []byte, assessmentSHA, title string, links []AgentFindingEvidence) (AgentFindingRecord, bool, error) {
	var out AgentFindingRecord
	var nodeTitle string
	var materialID int64
	var storedJSON []byte
	err := tx.QueryRowContext(ctx, `SELECT n.id,v.version,v.label,v.artifact_id,v.artifact_version,av.content,encode(av.sha256,'hex'),a.material_id
		FROM graph_nodes n JOIN graph_node_versions v ON (v.project_id,v.node_id,v.graph)=(n.project_id,n.id,n.graph)
		JOIN artifacts a ON (a.project_id,a.id)=(v.project_id,v.artifact_id)
		JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(v.project_id,v.artifact_id,v.artifact_version)
		WHERE n.project_id=$1 AND n.graph='exploration' AND n.kind='conclusion' AND n.node_key=$2 AND v.version=1`,
		project, nodeKey).Scan(&out.ConclusionID, &out.ConclusionVersion, &nodeTitle, &out.ArtifactID, &out.ArtifactVersion, &storedJSON, &out.AssessmentSHA256, &materialID)
	if err == sql.ErrNoRows {
		return AgentFindingRecord{}, false, nil
	}
	if err != nil {
		return AgentFindingRecord{}, false, err
	}
	if nodeTitle != strings.TrimSpace(title) || materialID != expectedMaterialID || out.AssessmentSHA256 != assessmentSHA || !bytes.Equal(storedJSON, assessmentJSON) {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	var storedGoal, storedGoalVersion, currentConclusionVersion int64
	var currentEvidenceSet sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT f.id,f.goal_id,f.goal_version,f.conclusion_version,f.evidence_set_version FROM findings f
		WHERE f.project_id=$1 AND f.conclusion_id=$2 AND f.goal_id=$3 AND f.goal_version=$4
		AND EXISTS(SELECT 1 FROM finding_evidence_set_items si JOIN graph_edges se ON (se.project_id,se.id)=(si.project_id,si.edge_id)
		WHERE si.project_id=f.project_id AND si.finding_id=f.id AND si.version=1
		AND (se.to_node_id,se.to_version)=(f.conclusion_id,1) AND se.kind='supports')`,
		project, out.ConclusionID, goalID, goalVersion).Scan(&out.FindingID, &storedGoal, &storedGoalVersion, &currentConclusionVersion, &currentEvidenceSet)
	if err == sql.ErrNoRows {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	if err != nil {
		return AgentFindingRecord{}, false, err
	}
	if storedGoal != goalID || storedGoalVersion != goalVersion || currentConclusionVersion < out.ConclusionVersion || !currentEvidenceSet.Valid {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	var setExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM finding_evidence_sets WHERE project_id=$1 AND finding_id=$2 AND version=1)`, project, out.FindingID).Scan(&setExists); err != nil {
		return AgentFindingRecord{}, false, err
	}
	if !setExists {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	out.FindingRevision = 1
	storedLinks, err := readAgentFindingLinks(ctx, tx, project, out.FindingID)
	if err != nil {
		return AgentFindingRecord{}, false, err
	}
	if !sameAgentFindingLinks(storedLinks, links) {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	if materialID <= 0 {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	out.EvidenceSetVersion = 1
	return out, true, nil
}

func readAgentFindingLinks(ctx context.Context, tx *sql.Tx, project, findingID int64) ([]AgentFindingEvidence, error) {
	rows, err := tx.QueryContext(ctx, `SELECT l.observation_id,l.observation_version,l.id
		FROM finding_evidence_set_items i JOIN observation_evidence l ON (l.project_id,l.id)=(i.project_id,i.link_id)
		JOIN graph_edges e ON (e.project_id,e.id)=(i.project_id,i.edge_id)
		JOIN findings f ON (f.project_id,f.id)=(i.project_id,i.finding_id)
		WHERE i.project_id=$1 AND i.finding_id=$2 AND i.version=1
		AND e.graph='exploration' AND e.kind='supports'
		AND (e.from_node_id,e.from_version)=(l.observation_id,l.observation_version)
		AND (e.to_node_id,e.to_version)=(f.conclusion_id,1)
		ORDER BY l.observation_id,l.observation_version,l.id`, project, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentFindingEvidence
	for rows.Next() {
		var item AgentFindingEvidence
		if err := rows.Scan(&item.ObservationID, &item.ObservationVersion, &item.LinkID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func sameAgentFindingLinks(a, b []AgentFindingEvidence) bool {
	left := append([]AgentFindingEvidence(nil), a...)
	right := append([]AgentFindingEvidence(nil), b...)
	sort.Slice(left, func(i, j int) bool { return left[i].LinkID < left[j].LinkID })
	sort.Slice(right, func(i, j int) bool { return right[i].LinkID < right[j].LinkID })
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
