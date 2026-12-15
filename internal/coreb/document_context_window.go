package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/modelcapacity"
)

// The policy is snapshotted on the first invocation of every new contract-v2
// conversation. The JSON key and the type names below keep their original
// "document" spelling so existing receipts and their readers stay compatible;
// the policy itself is shared by document reviews, research steps and workers.
const defaultDocumentWindowTokens = modelcapacity.DefaultWindowTokens
const documentTokenPolicy = 2

type documentWindowPolicy struct {
	Version          int `json:"policy_version"`
	ConfiguredTokens int `json:"configured_window_tokens"`
}

type documentContextWindow struct {
	documentWindowPolicy
	PreflightMeasurement string `json:"preflight_measurement"`
	EffectiveTokens      int    `json:"effective_window_tokens,omitempty"`
	AvailableInputTokens *int   `json:"available_input_tokens,omitempty"`
	MessageBytes         int    `json:"message_bytes"`
	ProfileByteLimit     int    `json:"profile_byte_limit"`
}

// contextWindowApplies reports whether a new contract-v2 conversation receives
// the platform Token window. Signed-reference conversations keep their older
// frozen admission semantics.
func contextWindowApplies(c *Contracts) bool {
	return c != nil && c.SignedReferenceGrant == "" && c.Protocol != signedReferenceProtocol()
}

func (p documentWindowPolicy) supported() bool {
	return (p.Version == 1 || p.Version == documentTokenPolicy) && p.ConfiguredTokens > 0
}

// The first invocation fixes the window for the conversation, including when
// that invocation is rejected. A conversation whose first receipt has no policy
// (including every conversation created before this policy existed) stays legacy.
func readDocumentWindow(ctx context.Context, tx *sql.Tx, project, conversation int64) (documentWindowPolicy, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT capacity->'document_context_window' FROM coreb_invocations
		WHERE project_id=$1 AND conversation_id=$2 ORDER BY id LIMIT 1`, project, conversation).Scan(&raw); err != nil {
		return documentWindowPolicy{}, err
	}
	var p documentWindowPolicy
	if len(raw) != 0 && (json.Unmarshal(raw, &p) != nil || !p.supported()) {
		return documentWindowPolicy{}, errors.New("invalid frozen document context window")
	}
	return p, nil
}

func measureDocumentWindow(p documentWindowPolicy, r modelcapacity.Report, bytes, byteLimit int) documentContextWindow {
	window := documentContextWindow{documentWindowPolicy: p, PreflightMeasurement: "unknown",
		MessageBytes: bytes, ProfileByteLimit: byteLimit}
	if r.CountMode == "exact" {
		window.PreflightMeasurement = "exact"
		total, available := modelcapacity.WindowBudget(p.ConfiguredTokens, r.ContextWindow, r.OutputReserve, r.SafetyMargin)
		window.EffectiveTokens = total
		window.AvailableInputTokens = &available
	}
	return window
}

// Both renderings have already gone through the same checks. Never turn a
// rejected rendering into an accepted one, or credit a different source
// selection as compression. The older byte-only rule is kept only for receipts
// that predate the version-2 Token policy.
func (p documentWindowPolicy) preferHistoryView(original, candidate prepared) (bool, *modelcapacity.CompressionMeter) {
	accepted := candidate.state == "accepted"
	if p.Version != documentTokenPolicy {
		return accepted || (isOverBudget(candidate) && len(candidate.messages) < len(original.messages)), nil
	}
	if !accepted && !isOverBudget(candidate) {
		return false, nil
	}
	a, okA := original.capacity.(string)
	b, okB := candidate.capacity.(string)
	if !okA || !okB || original.data != candidate.data {
		// A transport refusal can precede tokenization. Preserve only an
		// independently admitted alternative; there is no measurable delta.
		return accepted, nil
	}
	change := modelcapacity.CompareDocumentCounts([]byte(a), []byte(b), original.inputHash, candidate.inputHash)
	if !change.Comparable {
		return accepted, nil
	}
	if *change.Saved <= 0 {
		return false, nil
	}
	return true, &change
}

func (w documentContextWindow) exceedsTokens(r modelcapacity.Report) bool {
	return w.AvailableInputTokens != nil && r.InputTokens > *w.AvailableInputTokens
}

func saveDocumentWindow(v *prepared, policy documentWindowPolicy, byteLimit int) error {
	record := make(map[string]json.RawMessage)
	var r modelcapacity.Report
	if value, ok := v.capacity.(string); ok {
		raw := []byte(value)
		if err := json.Unmarshal(raw, &r); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return err
		}
	}
	w := measureDocumentWindow(policy, r, len(v.messages), byteLimit)
	raw, err := json.Marshal(w)
	if err != nil {
		return err
	}
	record["document_context_window"] = raw
	raw, err = json.Marshal(record)
	if err == nil {
		v.capacity = string(raw)
	}
	return err
}
