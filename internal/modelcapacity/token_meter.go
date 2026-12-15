package modelcapacity

import "encoding/json"

// DefaultWindowTokens is the platform default, not evidence that a particular
// provider accepts this window. A historical limit must come from its receipt.
const DefaultWindowTokens = 128 * 1024

// WindowBudget reports total context and the part available for a rendered input.
// Transport limits and usage reported after the call are independent of it.
func WindowBudget(configured, deployment, reserve, margin int) (int, int) {
	if configured <= 0 || deployment <= 0 || reserve < 0 || margin < 0 {
		return 0, 0
	}
	total := min(configured, deployment)
	return total, max(0, max(0, total-reserve)-margin)
}

// TokenMeter is a read-only projection of one invocation, never a dispatch
// instruction. A missing count is unknown. Zero is a recorded measurement.
type TokenMeter struct {
	Version          int               `json:"version"`
	DefaultWindow    int               `json:"default_window_tokens"`
	ConfiguredWindow *int              `json:"configured_window_tokens,omitempty"`
	DeploymentWindow *int              `json:"deployment_window_tokens,omitempty"`
	EffectiveWindow  *int              `json:"effective_window_tokens,omitempty"`
	InputLimit       *int              `json:"available_input_tokens,omitempty"`
	Remaining        *int              `json:"remaining_input_tokens,omitempty"`
	Measurement      string            `json:"preflight_measurement"`
	Input            *int              `json:"input_tokens,omitempty"`
	Reported         *int64            `json:"reported_input_tokens,omitempty"`
	Compression      *CompressionMeter `json:"compression,omitempty"`
}

// CompressionMeter describes two renderings of the same selected material.
// Savings can be negative. Never infer a token count from a byte length.
type CompressionMeter struct {
	Before     *int `json:"before_tokens,omitempty"`
	After      *int `json:"after_tokens,omitempty"`
	Saved      *int `json:"saved_tokens,omitempty"`
	Comparable bool `json:"comparable"`
}

type countIdentity struct {
	Contract  string `json:"contract_sha256"`
	Model     string `json:"model_sha256"`
	Tokenizer string `json:"tokenizer_ref"`
	Template  string `json:"template_sha256"`
}

func exactInput(raw []byte, digest string) (*int, countIdentity) {
	var r struct {
		countIdentity
		Mode   string `json:"count_mode"`
		Input  *int   `json:"input_tokens"`
		Digest string `json:"messages_sha256"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Mode != "exact" || r.Input == nil || *r.Input < 0 ||
		(digest != "" && r.Digest != digest) {
		return nil, countIdentity{}
	}
	return r.Input, r.countIdentity
}

// CompareDocumentCounts compares two counts only for identical selected material
// with matching, fully specified tokenizer and template identities. The caller
// checks the material selection, and the digests bind each count to its input.
func CompareDocumentCounts(before, after []byte, beforeHash, afterHash string) CompressionMeter {
	left, a := exactInput(before, beforeHash)
	right, b := exactInput(after, afterHash)
	c := CompressionMeter{Before: left, After: right}
	if beforeHash != "" && afterHash != "" && left != nil && right != nil &&
		a == b && a.Contract != "" && a.Model != "" && a.Tokenizer != "" && a.Template != "" {
		diff := *left - *right
		c.Saved, c.Comparable = &diff, true
	}
	return c
}

// HistoryTokens projects the existing paired receipt. No tokenizer is invoked.
func HistoryTokens(history []byte) *CompressionMeter {
	type side struct {
		Native json.RawMessage `json:"native"`
		Digest string          `json:"messages_sha256"`
	}
	var h struct {
		Before side `json:"before"`
		After  side `json:"after"`
	}
	if len(history) == 0 || json.Unmarshal(history, &h) != nil {
		return nil
	}
	c := CompareDocumentCounts(h.Before.Native, h.After.Native, h.Before.Digest, h.After.Digest)
	return &c
}

// ReadTokenMeter reads stored counts only. Message byte limits are independent
// transport constraints and do not supply tokens or a model window.
func ReadTokenMeter(raw []byte, reported *int64) TokenMeter {
	m := TokenMeter{Version: 1, DefaultWindow: DefaultWindowTokens, Measurement: "unknown"}
	if reported != nil && *reported >= 0 {
		m.Reported = reported
	}
	var capacity struct {
		Mode        string            `json:"count_mode"`
		Window      *int              `json:"context_window"`
		Available   *int              `json:"available_input_tokens"`
		Input       *int              `json:"input_tokens"`
		Reserve     *int              `json:"output_reserve"`
		Margin      *int              `json:"safety_margin"`
		HistoryView string            `json:"history_view"`
		Compression *CompressionMeter `json:"document_compression"`
		Document    *struct {
			Version     int    `json:"policy_version"`
			Configured  int    `json:"configured_window_tokens"`
			Measurement string `json:"preflight_measurement"`
			Effective   *int   `json:"effective_window_tokens"`
			Available   *int   `json:"available_input_tokens"`
		} `json:"document_context_window"`
	}
	if json.Unmarshal(raw, &capacity) != nil {
		return m
	}
	w := capacity.Document
	if w != nil && (w.Version == 1 || w.Version == 2) && w.Configured > 0 {
		m.ConfiguredWindow = &w.Configured
		// The two tags describe the same lossless excerpt rendering: the
		// original document-review tag and the generic tag used by new
		// research-step and worker conversations.
		if w.Version == 2 && (capacity.HistoryView == "review-history@1" || capacity.HistoryView == "history-excerpt@1") {
			m.Compression = &CompressionMeter{}
		}
	}
	if capacity.Mode != "exact" {
		return m
	}
	if capacity.Input != nil && *capacity.Input >= 0 {
		m.Measurement, m.Input = "exact", capacity.Input
	}
	if m.Compression != nil {
		m.Compression.After = m.Input
		c := capacity.Compression
		if c != nil && c.Comparable && c.Before != nil && *c.Before >= 0 && c.After != nil && m.Input != nil &&
			*c.After == *m.Input && c.Saved != nil && *c.Saved == *c.Before-*c.After {
			m.Compression = c
		}
	}
	if capacity.Window == nil || *capacity.Window <= 0 {
		return m
	}
	m.DeploymentWindow = capacity.Window
	effective, available := capacity.Window, capacity.Available
	if w != nil {
		// Never silently substitute the larger deployment allowance for an
		// incomplete or unknown policy.
		if m.ConfiguredWindow == nil || w.Measurement != "exact" || w.Effective == nil ||
			*w.Effective != min(w.Configured, *capacity.Window) {
			return m
		}
		effective, available = w.Effective, w.Available
		if w.Version == 2 {
			if capacity.Reserve == nil || capacity.Margin == nil || available == nil {
				return m
			}
			window, limit := WindowBudget(w.Configured, *capacity.Window, *capacity.Reserve, *capacity.Margin)
			if window != *effective || limit != *available {
				return m
			}
		}
	}
	m.EffectiveWindow = effective
	if available == nil || *available < 0 || *available > *effective ||
		(capacity.Available != nil && *available > *capacity.Available) {
		return m
	}
	m.InputLimit = available
	if m.Input != nil {
		remaining := *available - *m.Input
		m.Remaining = &remaining
	}
	return m
}
