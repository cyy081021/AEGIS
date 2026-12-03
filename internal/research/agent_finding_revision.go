package research

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type agentFindingDecision struct {
	Key                     string `json:"decision_key"`
	FindingID               int64  `json:"finding_id"`
	PreviousFindingRevision int64  `json:"previous_finding_revision"`
	ExpectedRevision        int64  `json:"expected_revision"`
	EvidenceSetVersion      int64  `json:"evidence_set_version,omitempty"`
}

// ReviseAgentFindingTx appends a complete new agent assessment to the existing
// conclusion history and moves the Finding's current pointers atomically. The
// finding row revision is the CAS token; FindingRevision records that token at
// this assessment's commit. A retry with the same run/Invocation and previous CAS
// identity returns the already committed revision.
func ReviseAgentFindingTx(ctx context.Context, tx *sql.Tx, project, goalID, goalVersion, runID, invocationID int64,
	previous AgentFindingRecord, expectedRevision int64, assessmentJSON []byte, title string,
	links []AgentFindingEvidence) (AgentFindingRecord, error) {
	if tx == nil || project <= 0 || goalID <= 0 || goalVersion <= 0 || runID <= 0 || invocationID <= 0 || expectedRevision <= 0 {
		return AgentFindingRecord{}, platform.ErrInvalid
	}
	if _, err := validateAgentFindingInput(assessmentJSON, title, links); err != nil {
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
	if previous.FindingID <= 0 || previous.ConclusionID <= 0 || previous.ConclusionVersion <= 0 ||
		previous.ArtifactID <= 0 || previous.ArtifactVersion <= 0 || previous.EvidenceSetVersion <= 0 ||
		len(previous.AssessmentSHA256) != 64 {
		return AgentFindingRecord{}, platform.ErrInvalid
	}
	previousRevision := previous.FindingRevision
	if previousRevision == 0 && previous.ConclusionVersion == 1 { // legacy record without the additive JSON field
		previousRevision = 1
	}
	if previousRevision <= 0 {
		return AgentFindingRecord{}, platform.ErrConflict
	}

	key := agentFindingRevisionDecisionKey(project, actor, runID, invocationID, goalID, goalVersion,
		previous, expectedRevision)
	lockKey := "aegis:agent-finding-revise:" + strconv.FormatInt(project, 10) + ":" + strconv.FormatInt(previous.FindingID, 10)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lockKey); err != nil {
		return AgentFindingRecord{}, err
	}

	current, err := lockAgentFindingForRevision(ctx, tx, project, goalID, goalVersion, materialID, previous)
	if err != nil {
		return AgentFindingRecord{}, err
	}
	// Search committed history before enforcing the current CAS: a response may
	// have been lost and a later revision may already have advanced the Finding.
	if replay, found, err := readAgentFindingRevisionReplay(ctx, tx, project, materialID, previous, key,
		assessmentJSON, title, links, expectedRevision); err != nil {
		return AgentFindingRecord{}, err
	} else if found {
		return replay, nil
	}
	if current.archived || current.revision != expectedRevision || current.conclusionID != previous.ConclusionID ||
		current.conclusionVersion != previous.ConclusionVersion || current.evidenceSetVersion != previous.EvidenceSetVersion {
		return AgentFindingRecord{}, platform.ErrConflict
	}
	if current.status != "candidate" && current.status != "confirmed" && current.status != "refuted" && current.status != "insufficient" {
		return AgentFindingRecord{}, platform.ErrConflict
	}

	var maxConclusionVersion int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(version),0) FROM graph_node_versions WHERE project_id=$1 AND node_id=$2`,
		project, previous.ConclusionID).Scan(&maxConclusionVersion); err != nil {
		return AgentFindingRecord{}, err
	}
	if maxConclusionVersion != previous.ConclusionVersion {
		return AgentFindingRecord{}, platform.ErrConflict
	}
	decision := agentFindingDecision{
		Key: key, FindingID: previous.FindingID, PreviousFindingRevision: previousRevision,
		ExpectedRevision: expectedRevision, EvidenceSetVersion: current.evidenceSetVersion + 1,
	}
	body, err := agentFindingRevisionDocument(assessmentJSON, decision)
	if err != nil || len(body) > agentFindingAssessmentMaxBytes {
		return AgentFindingRecord{}, platform.ErrInvalid
	}
	meta, err := artifact.RecordOutputTx(ctx, tx, project, materialID, "agent-finding-assessment", body)
	if err != nil {
		return AgentFindingRecord{}, err
	}
	if err := platform.Audit(ctx, tx, project, "artifact.create", meta.ID); err != nil {
		return AgentFindingRecord{}, err
	}
	nextConclusionVersion := previous.ConclusionVersion + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
		VALUES($1,$2,$3,'exploration',$4,$5,$6)`, project, previous.ConclusionID, nextConclusionVersion,
		strings.TrimSpace(title), meta.ID, meta.Version); err != nil {
		return AgentFindingRecord{}, err
	}
	if err := platform.Audit(ctx, tx, project, "graph.node.update", previous.ConclusionID); err != nil {
		return AgentFindingRecord{}, err
	}

	nextEvidenceSetVersion := current.evidenceSetVersion + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO finding_evidence_sets(project_id,finding_id,version,created_by)
		VALUES($1,$2,$3,$4)`, project, previous.FindingID, nextEvidenceSetVersion, actor); err != nil {
		return AgentFindingRecord{}, err
	}
	for _, link := range links {
		edgeID, err := ensureAgentFindingRevisionSupportEdge(ctx, tx, project, link.ObservationID,
			link.ObservationVersion, previous.ConclusionID, nextConclusionVersion)
		if err != nil {
			return AgentFindingRecord{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO finding_evidence_set_items(project_id,finding_id,version,link_id,edge_id)
			VALUES($1,$2,$3,$4,$5)`, project, previous.FindingID, nextEvidenceSetVersion, link.LinkID, edgeID); err != nil {
			return AgentFindingRecord{}, err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE findings SET conclusion_version=$5,evidence_set_version=$6,
		status='candidate',revision=revision+1 WHERE project_id=$1 AND id=$2 AND goal_id=$3 AND goal_version=$4
		AND revision=$7 AND conclusion_id=$8 AND conclusion_version=$9 AND evidence_set_version=$10 AND archived=false`,
		project, previous.FindingID, goalID, goalVersion, nextConclusionVersion, nextEvidenceSetVersion,
		expectedRevision, previous.ConclusionID, previous.ConclusionVersion, previous.EvidenceSetVersion)
	if err != nil {
		return AgentFindingRecord{}, err
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return AgentFindingRecord{}, err
	}
	if changed != 1 {
		return AgentFindingRecord{}, platform.ErrConflict
	}
	if err := platform.Audit(ctx, tx, project, "finding.agent_assessment.revise", previous.FindingID); err != nil {
		return AgentFindingRecord{}, err
	}
	if err := platform.Audit(ctx, tx, project, "finding.evidence_set.propose", previous.FindingID); err != nil {
		return AgentFindingRecord{}, err
	}
	hash := sha256.Sum256(body)
	return AgentFindingRecord{
		FindingID: previous.FindingID, ConclusionID: previous.ConclusionID,
		ConclusionVersion: nextConclusionVersion, FindingRevision: expectedRevision + 1,
		ArtifactID: meta.ID, ArtifactVersion: meta.Version, AssessmentSHA256: hex.EncodeToString(hash[:]),
		EvidenceSetVersion: nextEvidenceSetVersion,
	}, nil
}

type agentFindingCurrent struct {
	revision           int64
	goalID             int64
	goalVersion        int64
	conclusionID       int64
	conclusionVersion  int64
	evidenceSetVersion int64
	status             string
	archived           bool
}

func lockAgentFindingForRevision(ctx context.Context, tx *sql.Tx, project, goalID, goalVersion, materialID int64,
	previous AgentFindingRecord) (agentFindingCurrent, error) {
	var current agentFindingCurrent
	var storedMaterialID int64
	err := tx.QueryRowContext(ctx, `SELECT f.revision,f.goal_id,f.goal_version,f.conclusion_id,f.conclusion_version,
		f.evidence_set_version,f.status,f.archived,a.material_id
		FROM findings f JOIN graph_node_versions v ON (v.project_id,v.node_id,v.version)=(f.project_id,f.goal_id,f.goal_version)
		JOIN artifacts a ON (a.project_id,a.id)=(v.project_id,v.artifact_id)
		WHERE f.project_id=$1 AND f.id=$2 FOR UPDATE OF f`, project, previous.FindingID).Scan(
		&current.revision, &current.goalID, &current.goalVersion, &current.conclusionID, &current.conclusionVersion,
		&current.evidenceSetVersion, &current.status, &current.archived, &storedMaterialID)
	if err == sql.ErrNoRows {
		return agentFindingCurrent{}, platform.ErrConflict
	}
	if err != nil {
		return agentFindingCurrent{}, err
	}
	if current.goalID != goalID || current.goalVersion != goalVersion || storedMaterialID != materialID ||
		current.conclusionID != previous.ConclusionID {
		return agentFindingCurrent{}, platform.ErrConflict
	}
	if err := validateAgentFindingPreviousRecord(ctx, tx, project, materialID, previous); err != nil {
		return agentFindingCurrent{}, err
	}
	if err := validateAgentFindingPreviousEvidenceSet(ctx, tx, project, previous); err != nil {
		return agentFindingCurrent{}, err
	}
	return current, nil
}

func validateAgentFindingPreviousRecord(ctx context.Context, tx *sql.Tx, project, materialID int64, previous AgentFindingRecord) error {
	var nodeKind, nodeGraph, label string
	var artifactID, artifactVersion int64
	var sha string
	var storedMaterial int64
	err := tx.QueryRowContext(ctx, `SELECT n.kind,n.graph,v.label,v.artifact_id,v.artifact_version,
		encode(av.sha256,'hex'),a.material_id
		FROM graph_nodes n JOIN graph_node_versions v ON (v.project_id,v.node_id,v.graph)=(n.project_id,n.id,n.graph)
		JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(v.project_id,v.artifact_id,v.artifact_version)
		JOIN artifacts a ON (a.project_id,a.id)=(v.project_id,v.artifact_id)
		WHERE n.project_id=$1 AND n.id=$2 AND v.version=$3`, project, previous.ConclusionID, previous.ConclusionVersion).Scan(
		&nodeKind, &nodeGraph, &label, &artifactID, &artifactVersion, &sha, &storedMaterial)
	if err == sql.ErrNoRows {
		return platform.ErrConflict
	}
	if err != nil {
		return err
	}
	var evidenceSetExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM finding_evidence_sets WHERE project_id=$1 AND finding_id=$2 AND version=$3)`,
		project, previous.FindingID, previous.EvidenceSetVersion).Scan(&evidenceSetExists); err != nil {
		return err
	}
	if nodeKind != "conclusion" || nodeGraph != "exploration" || strings.TrimSpace(label) == "" ||
		artifactID != previous.ArtifactID || artifactVersion != previous.ArtifactVersion ||
		sha != previous.AssessmentSHA256 || storedMaterial != materialID || !evidenceSetExists {
		return platform.ErrConflict
	}
	return nil
}

func validateAgentFindingPreviousEvidenceSet(ctx context.Context, tx *sql.Tx, project int64, previous AgentFindingRecord) error {
	var count int64
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM finding_evidence_set_items i
		JOIN observation_evidence l ON (l.project_id,l.id)=(i.project_id,i.link_id)
	JOIN graph_edges e ON (e.project_id,e.id)=(i.project_id,i.edge_id)
	WHERE i.project_id=$1 AND i.finding_id=$2 AND i.version=$3 AND e.graph='exploration' AND e.kind='supports'
	AND (e.from_node_id,e.from_version)=(l.observation_id,l.observation_version)
	AND (e.to_node_id,e.to_version)=($4,$5)`, project, previous.FindingID, previous.EvidenceSetVersion,
		previous.ConclusionID, previous.ConclusionVersion).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		return platform.ErrConflict
	}
	return nil
}

func agentFindingRevisionDecisionKey(project int64, actor string, runID, invocationID, goalID, goalVersion int64,
	previous AgentFindingRecord, expectedRevision int64) string {
	identity := strings.Join([]string{
		strconv.FormatInt(project, 10), actor, strconv.FormatInt(runID, 10), strconv.FormatInt(invocationID, 10),
		"finding-revision@1",
	}, "\x00")
	hash := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(hash[:])
}

func agentFindingRevisionDocument(assessmentJSON []byte, decision agentFindingDecision) ([]byte, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(assessmentJSON, &document); err != nil || document == nil {
		return nil, platform.ErrInvalid
	}
	if _, exists := document["agent_decision"]; exists {
		return nil, platform.ErrInvalid
	}
	decisionJSON, err := json.Marshal(decision)
	if err != nil {
		return nil, err
	}
	document["agent_decision"] = decisionJSON
	return json.Marshal(document)
}

func ensureAgentFindingRevisionSupportEdge(ctx context.Context, tx *sql.Tx, project, observationID, observationVersion,
	conclusionID, conclusionVersion int64) (int64, error) {
	var edgeID int64
	err := tx.QueryRowContext(ctx, `INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind)
		VALUES($1,'exploration',$2,$3,$4,$5,'supports')
		ON CONFLICT(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) DO NOTHING RETURNING id`,
		project, observationID, observationVersion, conclusionID, conclusionVersion).Scan(&edgeID)
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `SELECT id FROM graph_edges WHERE project_id=$1 AND graph='exploration'
			AND from_node_id=$2 AND from_version=$3 AND to_node_id=$4 AND to_version=$5 AND kind='supports'`,
			project, observationID, observationVersion, conclusionID, conclusionVersion).Scan(&edgeID)
	}
	return edgeID, err
}

func readAgentFindingRevisionReplay(ctx context.Context, tx *sql.Tx, project, materialID int64, previous AgentFindingRecord,
	key string, assessmentJSON []byte, title string, links []AgentFindingEvidence, expectedRevision int64) (AgentFindingRecord, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT v.version,v.label,v.artifact_id,v.artifact_version,av.content,encode(av.sha256,'hex')
		FROM graph_node_versions v JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(v.project_id,v.artifact_id,v.artifact_version)
		WHERE v.project_id=$1 AND v.node_id=$2 AND v.version>1 ORDER BY v.version`, project, previous.ConclusionID)
	if err != nil {
		return AgentFindingRecord{}, false, err
	}
	type row struct {
		version         int64
		label           string
		artifactID      int64
		artifactVersion int64
		content         []byte
		sha             string
	}
	var found *row
	for rows.Next() {
		item := new(row)
		if err := rows.Scan(&item.version, &item.label, &item.artifactID, &item.artifactVersion, &item.content, &item.sha); err != nil {
			rows.Close()
			return AgentFindingRecord{}, false, err
		}
		var document map[string]json.RawMessage
		if json.Unmarshal(item.content, &document) != nil {
			continue
		}
		var decision agentFindingDecision
		if json.Unmarshal(document["agent_decision"], &decision) == nil && decision.Key == key {
			if found != nil {
				rows.Close()
				return AgentFindingRecord{}, false, platform.ErrConflict
			}
			found = item
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return AgentFindingRecord{}, false, err
	}
	if err := rows.Close(); err != nil {
		return AgentFindingRecord{}, false, err
	}
	if found == nil {
		return AgentFindingRecord{}, false, nil
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(found.content, &stored); err != nil {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	var decision agentFindingDecision
	if err := json.Unmarshal(stored["agent_decision"], &decision); err != nil {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	previousRevision := previous.FindingRevision
	if previousRevision == 0 && previous.ConclusionVersion == 1 {
		previousRevision = 1
	}
	expectedBase, err := agentFindingRevisionDocument(assessmentJSON, agentFindingDecision{
		Key: key, FindingID: previous.FindingID, PreviousFindingRevision: previousRevision,
		ExpectedRevision: expectedRevision,
	})
	if err != nil {
		return AgentFindingRecord{}, false, err
	}
	// The stored document is read back through a map, whose keys come out sorted,
	// while the expected document is written from a struct in field order. Compare
	// both after the same normalisation, so a replay is judged on what it says
	// rather than on how Go happened to order the members.
	deleteDecisionEvidenceVersion(stored)
	storedBase, err := canonicalFindingDocument(stored)
	if err != nil {
		return AgentFindingRecord{}, false, err
	}
	expectedBase, err = canonicalFindingBytes(expectedBase)
	if err != nil {
		return AgentFindingRecord{}, false, err
	}
	if found.label != strings.TrimSpace(title) || !bytes.Equal(storedBase, expectedBase) || decision.FindingID != previous.FindingID ||
		decision.PreviousFindingRevision != previousRevision || decision.ExpectedRevision != expectedRevision || found.version != previous.ConclusionVersion+1 ||
		decision.EvidenceSetVersion <= previous.EvidenceSetVersion {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	var material int64
	if err := tx.QueryRowContext(ctx, `SELECT material_id FROM artifacts WHERE project_id=$1 AND id=$2`, project, found.artifactID).Scan(&material); err != nil {
		return AgentFindingRecord{}, false, err
	}
	if material != materialID {
		return AgentFindingRecord{}, false, platform.ErrConflict
	}
	if err := verifyAgentFindingVersionLinks(ctx, tx, project, previous.FindingID, decision.EvidenceSetVersion,
		previous.ConclusionID, found.version, links); err != nil {
		return AgentFindingRecord{}, false, err
	}
	return AgentFindingRecord{
		FindingID: previous.FindingID, ConclusionID: previous.ConclusionID,
		ConclusionVersion: found.version, FindingRevision: expectedRevision + 1,
		ArtifactID: found.artifactID, ArtifactVersion: found.artifactVersion,
		AssessmentSHA256: found.sha, EvidenceSetVersion: decision.EvidenceSetVersion,
	}, true, nil
}

// canonicalFindingDocument re-encodes a stored document through the same map the
// comparison uses, dropping the field that is expected to differ.
func canonicalFindingDocument(document map[string]json.RawMessage) ([]byte, error) {
	deleteDecisionEvidenceVersion(document)
	return json.Marshal(document)
}

// canonicalFindingBytes applies the same treatment to an expected document.
func canonicalFindingBytes(raw []byte) ([]byte, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	return canonicalFindingDocument(document)
}

func deleteDecisionEvidenceVersion(document map[string]json.RawMessage) {
	var decision map[string]json.RawMessage
	if json.Unmarshal(document["agent_decision"], &decision) != nil {
		return
	}
	delete(decision, "evidence_set_version")
	updated, _ := json.Marshal(decision)
	document["agent_decision"] = updated
}

func verifyAgentFindingVersionLinks(ctx context.Context, tx *sql.Tx, project, findingID, setVersion, conclusionID,
	conclusionVersion int64, links []AgentFindingEvidence) error {
	rows, err := tx.QueryContext(ctx, `SELECT l.observation_id,l.observation_version,l.id
		FROM finding_evidence_set_items i JOIN observation_evidence l ON (l.project_id,l.id)=(i.project_id,i.link_id)
		JOIN graph_edges e ON (e.project_id,e.id)=(i.project_id,i.edge_id)
		WHERE i.project_id=$1 AND i.finding_id=$2 AND i.version=$3 AND e.graph='exploration' AND e.kind='supports'
		AND (e.from_node_id,e.from_version)=(l.observation_id,l.observation_version)
		AND (e.to_node_id,e.to_version)=($4,$5) ORDER BY l.observation_id,l.observation_version,l.id`,
		project, findingID, setVersion, conclusionID, conclusionVersion)
	if err != nil {
		return err
	}
	var stored []AgentFindingEvidence
	for rows.Next() {
		var link AgentFindingEvidence
		if err := rows.Scan(&link.ObservationID, &link.ObservationVersion, &link.LinkID); err != nil {
			rows.Close()
			return err
		}
		stored = append(stored, link)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if !sameAgentFindingLinks(stored, links) {
		return platform.ErrConflict
	}
	return nil
}
