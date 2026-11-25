package server

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const maxContextViewBytes = 1 << 20

// registerContextContract exposes the public configuration contract and a bounded,
// content-free view of the immutable context captured for a session.
func registerContextContract(add routeAdder, db *sql.DB) {
	add("GET /v1/agent-config-contract", 200, func(r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, platform.ErrInvalid
		}
		return agentConfigContract, nil
	})
	add("GET /v1/projects/{project}/agent-sessions/{session}/context", 200, func(r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, platform.ErrInvalid
		}
		p, id := pathID(r, "project"), pathID(r, "session")
		if p <= 0 || id <= 0 {
			return nil, platform.ErrInvalid
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if err = platform.Authorize(r.Context(), tx, p, "viewer"); err != nil {
			return nil, err
		}
		var messagesRaw []byte
		var provider, capability, model, invocationState string
		var promptHash, snapData, snapDigest, snapProfile, snapVersion, snapBudget sql.NullString
		err = tx.QueryRowContext(r.Context(), `SELECT s.snapshot->>'data',s.snapshot->>'digest',s.snapshot->>'profile',s.snapshot->>'version',s.snapshot->>'budget',
 jsonb_path_query_array(i.effective_messages,'$[*] ? (@.role == "user")'),s.provider,s.capability,i.model_identity,i.state,i.prompt_sha256
 FROM agent_sessions s JOIN agent_model_invocations i ON i.session_id=s.id WHERE s.project_id=$1 AND s.id=$2`, p, id).
			Scan(&snapData, &snapDigest, &snapProfile, &snapVersion, &snapBudget, &messagesRaw, &provider, &capability, &model, &invocationState, &promptHash)
		if err != nil {
			return nil, err
		}
		if len(snapData.String) > maxContextViewBytes || len(messagesRaw) > maxContextViewBytes {
			return nil, platform.ErrInvalid
		}
		data := snapData.String
		sources, dataKnown := archivedSources(data, snapProfile.String, snapVersion.String)
		sourceViews := make([]map[string]any, 0)
		if dataKnown {
			for _, source := range sources {
				view := sourceMetadata(source)
				sourceViews = append(sourceViews, view)
			}
		}
		delivery := "unknown"
		callRecorded := false
		if len(messagesRaw) > 0 && json.Valid(messagesRaw) {
			var messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			}
			if json.Unmarshal(messagesRaw, &messages) == nil && len(messages) == 1 {
				for _, m := range messages {
					if m.Role != "user" || invocationState == "pending" || invocationState == "skipped" {
						continue
					}
					var user struct {
						Archive json.RawMessage `json:"archive"`
					}
					callRecorded = dataKnown && json.Unmarshal([]byte(m.Content), &user) == nil && len(user.Archive) > 0 && sameJSON(user.Archive, []byte(data))
				}
			}
		}
		if callRecorded {
			delivery = "call_recorded"
		} else {
			for _, source := range sourceViews {
				source["prepared_delivery"] = source["delivery"]
				source["delivery"] = "unknown"
			}
		}
		var dataHash any
		if dataKnown {
			h := sha256.Sum256([]byte(data))
			dataHash = hex.EncodeToString(h[:])
		}
		out := map[string]any{
			"session_id": id, "profile": nullable(snapProfile), "profile_version": parseOptionalInt(snapVersion),
			"provider": provider, "model": model, "capability": capability, "budget_bytes": parseOptionalInt(snapBudget),
			"snapshot_sha256": nullable(snapDigest), "data_sha256": dataHash,
			"invocation_state": invocationState, "effective_messages_sha256": nullable(promptHash),
			"delivery": delivery, "delivery_note": "call_recorded means effective_messages were persisted for a provider call; it does not prove remote receipt.", "sources": sourceViews,
			"summary_generated": false, "summary_status": "not_generated",
		}
		if !dataKnown {
			out["delivery"] = "unknown"
			out["delivery_reason"] = "saved_snapshot_format_unrecognized_or_incomplete"
		}
		return out, tx.Commit()
	})
}

var agentConfigContract = map[string]any{
	"version": "0.4.1",
	"fields": map[string]any{
		"runtime_control":         []string{"system", "provider", "model", "capability", "budget"},
		"prompt_visible_metadata": []string{"profile", "version", "role", "domain", "goal", "template", "context", "workflow", "parameters", "source_refs", "source_provenance"},
		"resolution_inputs":       []string{"components"},
		"recorded_only":           []string{"snapshot.digest", "effective_messages", "prompt_sha256"},
		"reserved":                []string{"generated_source_summary", "source_summary_text"},
	},
	"field_notes":        map[string]string{"system": "Included in the system message; direct prompt instruction text.", "provider": "Selects the configured provider implementation.", "model": "Selects and validates provider identity.", "capability": "Selects the bounded deterministic archive tool; its output is measurements or digest metadata, not a text summary.", "budget": "Bounds serialized snapshot bytes; a source over budget is omitted with reason budget.", "profile": "The request selector resolves config; profile name is then included in user data as provenance.", "version": "The request selector pins config; selected version is then included in user data as provenance.", "role": "Serialized in the user data as a role label.", "domain": "Serialized in the user data as a domain label.", "goal": "Serialized in the user data as a goal label.", "template": "Recorded as metadata only; no template registry is invoked.", "context": "Recorded as metadata only; no context resolver is invoked.", "workflow": "Recorded as metadata only; no workflow engine is invoked.", "parameters": "Recorded in snapshot/config and user data; not interpreted as sampling controls.", "components": "Versioned config inputs resolved before snapshot creation; their resolved values can change config fields, while the references themselves are retained for provenance."},
	"delivery_kinds":     []string{"raw_content", "transformed_text", "summary", "metadata_only", "unknown"},
	"summary":            map[string]any{"generated": false, "status": "not_generated", "note": "No source summary is generated by this runtime."},
	"capability_outputs": map[string]string{"words@1": "word count", "lines@1": "line count", "digest@1": "SHA-256 and byte length of serialized archive data; this is metadata, not a semantic summary."},
	"hashes":             map[string]string{"source_sha256": "SHA-256 of source bytes when known; artifact hashes cover original artifact bytes; absent hashes are unknown.", "data_sha256": "SHA-256 of the exact serialized snapshot data string in UTF-8.", "effective_messages_sha256": "SHA-256 of the exact serialized provider message array when invocation began.", "snapshot_sha256": "Snapshot digest over selected config and user-layer data; it is not a source hash."},
	"limits":             map[string]int{"max_preview_sources": 100, "max_session_sources": 16, "max_source_bytes": 1 << 20, "max_tool_input_bytes": agentcap.MaxInputBytes, "max_profile_budget_bytes": agentconfig.MaxBudget, "max_context_view_bytes": maxContextViewBytes},
}

// savedSource contains only the fields the v0.4 archive compiler actually emitted.
// Decode bigint references directly as int64, including nested evidence links.
type savedSource struct {
	Ref        agentconfig.Ref `json:"ref"`
	Label      string          `json:"label"`
	Content    *string         `json:"content"`
	SHA256     string          `json:"sha256"`
	ByteLength *int64          `json:"byte_length"`
	Provenance struct {
		Omitted           string `json:"content_omitted,omitempty"`
		Filename          string `json:"filename,omitempty"`
		MaterialID        int64  `json:"material_id,omitempty"`
		ArtifactID        int64  `json:"artifact_id,omitempty"`
		ArtifactVersion   int64  `json:"artifact_version,omitempty"`
		Status            string `json:"status,omitempty"`
		Revision          int64  `json:"revision,omitempty"`
		GoalID            int64  `json:"goal_id,omitempty"`
		GoalVersion       int64  `json:"goal_version,omitempty"`
		ConclusionID      int64  `json:"conclusion_id,omitempty"`
		ConclusionVersion int64  `json:"conclusion_version,omitempty"`
		SetVersion        int64  `json:"evidence_set_version,omitempty"`
		EvidenceItems     []struct {
			LinkID int64 `json:"link_id"`
			EdgeID int64 `json:"edge_id"`
		} `json:"evidence_items,omitempty"`
	} `json:"provenance"`
}

func sourceMetadata(s savedSource) map[string]any {
	out := map[string]any{"ref": s.Ref, "delivery": "unknown", "hash_scope": "unknown", "provenance": s.Provenance}
	if s.Label != "" {
		out["label"] = s.Label
	}
	digest, err := hex.DecodeString(s.SHA256)
	validHash := err == nil && len(digest) == sha256.Size
	if validHash {
		out["sha256"] = s.SHA256
		switch s.Ref.Kind {
		case "material", "evidence":
			out["hash_scope"] = "UTF-8 source content bytes"
		case "artifact":
			out["hash_scope"] = "original artifact bytes"
		}
	}
	if s.ByteLength != nil {
		out["byte_length"] = *s.ByteLength
	}
	if s.Content != nil {
		length := len(*s.Content)
		if s.ByteLength == nil {
			out["byte_length"] = length
		}
		switch s.Ref.Kind {
		case "material", "evidence":
			out["delivery"] = "raw_content"
		case "artifact":
			out["serialized_text_byte_length"] = length
			sum := sha256.Sum256([]byte(*s.Content))
			switch {
			case !validHash:
				out["delivery_reason"] = "original_artifact_hash_unavailable_or_unrecognized"
			case hex.EncodeToString(sum[:]) == s.SHA256:
				out["delivery"] = "raw_content"
			case strings.ContainsRune(*s.Content, '\uFFFD'):
				out["delivery"] = "transformed_text"
				out["delivery_reason"] = "invalid_utf8_replaced_during_json_serialization"
			default:
				out["delivery_reason"] = "serialized_text_hash_does_not_match_original_artifact_bytes"
			}
		}
	} else {
		switch {
		case s.Provenance.Omitted == "budget":
			out["delivery"], out["omission_reason"] = "metadata_only", "budget"
		case s.Ref.Kind == "artifact":
			out["delivery"], out["omission_reason"] = "metadata_only", "artifact_body_not_embedded_in_snapshot"
		case s.Ref.Kind == "asset" || s.Ref.Kind == "exploration" || s.Ref.Kind == "finding":
			out["delivery"], out["omission_reason"] = "metadata_only", "reference_contains_metadata_only"
		case (s.Ref.Kind == "material" || s.Ref.Kind == "evidence") && validHash:
			out["delivery"], out["omission_reason"] = "metadata_only", "no_text_in_snapshot"
		}
	}
	out["prepared_delivery"] = out["delivery"]
	return out
}

func sameJSON(a, b []byte) bool {
	dec := func(raw []byte) (any, bool) {
		var v any
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.UseNumber()
		if d.Decode(&v) != nil {
			return nil, false
		}
		return v, true
	}
	x, ok := dec(a)
	if !ok {
		return false
	}
	y, ok := dec(b)
	return ok && reflect.DeepEqual(x, y)
}
func archivedSources(data, profile, version string) ([]savedSource, bool) {
	var archive struct {
		Layer   string        `json:"layer"`
		Profile string        `json:"profile"`
		Version int64         `json:"version"`
		Sources []savedSource `json:"sources"`
	}
	if err := json.Unmarshal([]byte(data), &archive); err != nil || archive.Layer != "user" ||
		profile == "" || archive.Profile != profile || archive.Version < 1 ||
		strconv.FormatInt(archive.Version, 10) != version || len(archive.Sources) < 1 || len(archive.Sources) > 16 {
		return nil, false
	}
	for _, s := range archive.Sources {
		if s.Ref.ID < 1 {
			return nil, false
		}
		switch s.Ref.Kind {
		case "material", "evidence":
			if s.Ref.Version != 0 {
				return nil, false
			}
		case "artifact", "asset", "exploration", "finding":
			if s.Ref.Version < 1 {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return archive.Sources, true
}
func nullable(n sql.NullString) any {
	if n.Valid {
		return n.String
	}
	return nil
}
func parseOptionalInt(n sql.NullString) any {
	if !n.Valid {
		return nil
	}
	value, err := strconv.ParseInt(n.String, 10, 64)
	if err != nil {
		return nil
	}
	return value
}
