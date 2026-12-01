package research

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Project only public assessment metadata. The Artifact remains the immutable
// source; private run, Invocation and Conversation identities are never joined.
func projectAgentAssessment(ctx context.Context, tx *sql.Tx, project, finding int64, obj json.RawMessage) (json.RawMessage, error) {
	var content []byte
	var artifact, version, conclusion int64
	err := tx.QueryRowContext(ctx, `SELECT av.content,v.artifact_id,v.artifact_version,v.version FROM findings f
	JOIN graph_nodes n ON (n.project_id,n.id)=(f.project_id,f.conclusion_id)
	JOIN graph_node_versions v ON (v.project_id,v.node_id,v.version)=(f.project_id,f.conclusion_id,f.conclusion_version)
	JOIN artifact_versions av ON (av.project_id,av.artifact_id,av.version)=(v.project_id,v.artifact_id,v.artifact_version)
	WHERE f.project_id=$1 AND f.id=$2 AND n.node_key LIKE 'agent-finding/%'`, project, finding).Scan(&content, &artifact, &version, &conclusion)
	if err == sql.ErrNoRows {
		return obj, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Contract string `json:"contract"`
		Revision *struct {
			Contract    string             `json:"contract"`
			Disposition string             `json:"disposition"`
			Reason      string             `json:"reason"`
			Previous    AgentFindingRecord `json:"previous"`
		} `json:"revision"`
	}
	if json.Unmarshal(content, &doc) != nil {
		return obj, nil
	}
	status := "assessed"
	if doc.Contract == "finding-revision@1" {
		if doc.Revision == nil || doc.Revision.Contract != doc.Contract || (doc.Revision.Disposition != "withdrawn" && doc.Revision.Disposition != "revised") {
			return obj, nil
		}
		status = doc.Revision.Disposition
	} else if doc.Contract != "finding-assessment@1" && doc.Contract != "finding-assessment@2" {
		return obj, nil
	}
	view := map[string]any{"contract": doc.Contract, "disposition": status, "conclusion_version": conclusion, "artifact_id": artifact, "artifact_version": version}
	if doc.Revision != nil {
		view["reason"] = doc.Revision.Reason
		view["previous"] = doc.Revision.Previous
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(obj, &fields); err != nil {
		return nil, err
	}
	fields["agent_assessment"], err = json.Marshal(view)
	if err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}
