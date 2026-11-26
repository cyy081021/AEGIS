package contextmanager

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// HistoryTurn references exact strings in Entries (indices start at one). A
// citation ordinal belongs to this turn alone. Role and chronology live on the
// occurrence, so sharing a dictionary entry never changes attribution.
type PriorHistorySource struct {
	Grant          int64  `json:"grant_id"`
	Conversation   int64  `json:"source_conversation_id"`
	Version        int64  `json:"summary_version"`
	SHA            string `json:"summary_sha256"`
	WireSHA        string `json:"wire_content_sha256"`
	WireBytes      int    `json:"wire_content_bytes"`
	Representation string `json:"representation"`
	Omission       string `json:"omission_reason"`
}

type HistoryTurn struct {
	PriorImport    *PriorHistorySource `json:"prior_import,omitempty"`
	UserSeq        int64               `json:"user_seq"`
	Fixed          []int               `json:"fixed_citations"`
	User           int                 `json:"user"`
	AssistantDraft int                 `json:"assistant_draft"`
}

type ExtractiveHistory struct {
	Representation string        `json:"representation"`
	Entries        []string      `json:"entries"`
	Turns          []HistoryTurn `json:"turns"`
}

type HistoryDictionary struct {
	view        ExtractiveHistory
	index       map[string]int
	repetitions int
}

func (d *HistoryDictionary) entry(value string) int {
	if d.index == nil {
		d.index = make(map[string]int)
		d.view.Representation = "extractive_history_v1"
	}
	if index, found := d.index[value]; found {
		d.repetitions++
		return index
	}
	d.view.Entries = append(d.view.Entries, value)
	index := len(d.view.Entries)
	d.index[value] = index
	return index
}

func (d *HistoryDictionary) Add(seq int64, citations []string, user, assistant string, prior *PriorHistorySource) HistoryTurn {
	turn := HistoryTurn{PriorImport: prior, UserSeq: seq, Fixed: make([]int, 0, len(citations))}
	for _, c := range citations {
		turn.Fixed = append(turn.Fixed, d.entry(c))
	}
	turn.User = d.entry(user)
	turn.AssistantDraft = d.entry(assistant)
	d.view.Turns = append(d.view.Turns, turn)
	return turn
}

func (d *HistoryDictionary) Render() (string, string, int, error) {
	raw, err := json.Marshal(d.view)
	sum := sha256.Sum256(raw)
	return string(raw), hex.EncodeToString(sum[:]), d.repetitions, err
}
