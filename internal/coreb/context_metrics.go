package coreb

import (
	"encoding/json"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// PrefixStabilityMetrics measures exact byte-level prefix stability between
// two consecutive effective_messages payloads sent to the model provider.
// Both denominators are reported explicitly to prevent ambiguous percentages.
type PrefixStabilityMetrics struct {
	PrevBytes                int     `json:"prev_bytes"`
	CurrBytes                int     `json:"curr_bytes"`
	CommonPrefixBytes        int     `json:"common_prefix_bytes"`
	PrefixRetentionOfPrevPct float64 `json:"prefix_retention_of_prev_pct"`
	PrefixRetentionOfCurrPct float64 `json:"prefix_retention_of_curr_pct"`
	CommonMessageCount       int     `json:"common_message_count"`
	PrevMessageCount         int     `json:"prev_message_count"`
	CurrMessageCount         int     `json:"curr_message_count"`
	FirstDivergedMsgIndex    int     `json:"first_diverged_msg_index"`
}

// MeasureTurnPrefixStability compares consecutive serialized message slices
// (message-by-message + byte-by-byte) to report exact prefix reuse and the
// first message index where divergence begins.
func MeasureTurnPrefixStability(prev, curr []agentruntime.Message) PrefixStabilityMetrics {
	prevRaw, _ := json.Marshal(prev)
	currRaw, _ := json.Marshal(curr)
	m := PrefixStabilityMetrics{
		PrevBytes:             len(prevRaw),
		CurrBytes:             len(currRaw),
		PrevMessageCount:      len(prev),
		CurrMessageCount:      len(curr),
		FirstDivergedMsgIndex: -1,
	}
	limit := min(len(prev), len(curr))
	commonMsgs := 0
	for commonMsgs < limit && prev[commonMsgs] == curr[commonMsgs] {
		commonMsgs++
	}
	m.CommonMessageCount = commonMsgs
	if commonMsgs < max(len(prev), len(curr)) {
		m.FirstDivergedMsgIndex = commonMsgs
	}
	byteLimit := min(len(prevRaw), len(currRaw))
	commonBytes := 0
	for commonBytes < byteLimit && prevRaw[commonBytes] == currRaw[commonBytes] {
		commonBytes++
	}
	m.CommonPrefixBytes = commonBytes
	if m.PrevBytes > 0 {
		m.PrefixRetentionOfPrevPct = float64(commonBytes) * 100.0 / float64(m.PrevBytes)
	}
	if m.CurrBytes > 0 {
		m.PrefixRetentionOfCurrPct = float64(commonBytes) * 100.0 / float64(m.CurrBytes)
	}
	return m
}

// TurnContextRecord captures one provider turn's observable context, cache,
// compaction, and cost metrics for unified inspection.
type TurnContextRecord struct {
	TurnIndex         int                     `json:"turn_index"`
	WireBytes         int                     `json:"wire_bytes"`
	InputTokens       int64                   `json:"input_tokens"`
	CacheHitTokens    int64                   `json:"cache_hit_tokens"`
	CacheWriteTokens  int64                   `json:"cache_write_tokens"`
	UncachedTokens    int64                   `json:"uncached_tokens"`
	CacheUsageKnown   bool                    `json:"cache_usage_known"`
	CompactionEpoch   int                     `json:"compaction_epoch"`
	CompactionFired   bool                    `json:"compaction_fired,omitempty"`
	SourceCount       int                     `json:"source_count"`
	PrefixStability   *PrefixStabilityMetrics `json:"prefix_stability,omitempty"`
}

// RunContextSummary aggregates turn-level context and cache observability metrics.
type RunContextSummary struct {
	TurnCount                int     `json:"turn_count"`
	ComparableTransitions    int     `json:"comparable_transitions"`
	NonCompactionTransitions int     `json:"non_compaction_transitions"`
	CompactionEvents         int     `json:"compaction_events"`
	MaxWireBytes             int     `json:"max_wire_bytes"`
	TotalInputTokens         int64   `json:"total_input_tokens"`
	TotalCacheHitTokens      int64   `json:"total_cache_hit_tokens"`
	TotalUncachedTokens      int64   `json:"total_uncached_tokens"`
	UnknownCacheTurns        int     `json:"unknown_cache_turns"`
	AvgNonCompactionPrevPct  float64 `json:"avg_non_compaction_prefix_of_prev_pct"`
	AvgNonCompactionCurrPct  float64 `json:"avg_non_compaction_prefix_of_curr_pct"`
	MinNonCompactionCurrPct  float64 `json:"min_non_compaction_prefix_of_curr_pct"`
}

// SummarizeRunContextMetrics aggregates a sequence of TurnContextRecords.
func SummarizeRunContextMetrics(records []TurnContextRecord) RunContextSummary {
	s := RunContextSummary{TurnCount: len(records)}
	var sumPrevPct, sumCurrPct float64
	minCurr := 100.0
	for _, r := range records {
		if r.WireBytes > s.MaxWireBytes {
			s.MaxWireBytes = r.WireBytes
		}
		s.TotalInputTokens += r.InputTokens
		if r.CacheUsageKnown {
			s.TotalCacheHitTokens += r.CacheHitTokens
			s.TotalUncachedTokens += r.UncachedTokens
		} else {
			s.UnknownCacheTurns++
		}
		if r.CompactionFired {
			s.CompactionEvents++
		}
		if r.PrefixStability != nil {
			s.ComparableTransitions++
			if !r.CompactionFired {
				s.NonCompactionTransitions++
				sumPrevPct += r.PrefixStability.PrefixRetentionOfPrevPct
				sumCurrPct += r.PrefixStability.PrefixRetentionOfCurrPct
				if r.PrefixStability.PrefixRetentionOfCurrPct < minCurr {
					minCurr = r.PrefixStability.PrefixRetentionOfCurrPct
				}
			}
		}
	}
	if s.NonCompactionTransitions > 0 {
		s.AvgNonCompactionPrevPct = sumPrevPct / float64(s.NonCompactionTransitions)
		s.AvgNonCompactionCurrPct = sumCurrPct / float64(s.NonCompactionTransitions)
		s.MinNonCompactionCurrPct = minCurr
	}
	return s
}
