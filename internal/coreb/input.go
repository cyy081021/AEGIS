package coreb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

// splitSharedResearchSystem separates a research-step v7+ system prompt into
// its role-invariant contract prefix (policy + task) and its role-specific
// persona block ("Role: ...\nDomain: ...\nGoal: ...\n<System>").
// Keeping the role-invariant contract in messages[0] and placing the role
// persona immediately after Turn 1's shared fixed sources lets Coordinator,
// parallel Workers, and independent Verifier share a byte-identical KV cache
// prefix across both the contract and all shared Turn 1 sources/observations.
func splitSharedResearchSystem(system string) (shared, persona string, ok bool) {
	idx := strings.Index(system, "\nRole: ")
	if idx <= 0 {
		return system, "", false
	}
	shared = system[:idx]
	persona = strings.TrimPrefix(system[idx:], "\n")
	if strings.TrimSpace(persona) == "" {
		return system, "", false
	}
	return shared, persona, true
}

const rolePersonaPrefix = "[role_persona]\n"

func prepareMessages(ctx context.Context, tx *sql.Tx, p, conversation, userSeq int64, system, userData string, budget int, v2 bool, h historySelection, doc ...bool) ([]byte, string, error) {
	document := len(doc) > 0 && doc[0]
	msgs := []agentruntime.Message{{Role: "system", Content: system}}
	var through int64
	var blocks []historySourceBlock
	var historyUsers []int
	var compactHistoryUsers []int
	personaInserted := false
	if h.local != nil {
		through = h.local.ThroughSeq
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: h.local.Content})
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.seq,m.role,m.content,coalesce(i.user_data,'') FROM coreb_messages m
 LEFT JOIN coreb_invocations i ON(i.project_id,i.conversation_id,i.user_seq)=(m.project_id,m.conversation_id,m.seq)
 WHERE m.project_id=$1 AND m.conversation_id=$2 AND m.seq<$3 AND m.seq>$5 AND (NOT $4 OR m.role='assistant' OR i.state='succeeded') ORDER BY m.seq`, p, conversation, userSeq, v2, through)
	if err != nil {
		return nil, "", err
	}
	for rows.Next() {
		var m agentruntime.Message
		var sourceData string
		var seq int64
		if err = rows.Scan(&seq, &m.Role, &m.Content, &sourceData); err != nil {
			rows.Close()
			return nil, "", err
		}
		var block *historySourceBlock
		if sourceData != "" {
			// Historical citation numbers resolve against that turn's fixed source list.
			b := historySourceBlock{sequence: seq}
			msgs, err = appendHistorySources(msgs, sourceData, v2, document, "historical", h.projectWorking != noWorkingHistory, &b)
			if err != nil {
				rows.Close()
				return nil, "", err
			}
			if len(b.sources) > 0 {
				blocks = append(blocks, b)
				block = &blocks[len(blocks)-1]
			}
		}
		if m.Role == "user" && h.rolePersona != "" && !personaInserted {
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: rolePersonaPrefix + h.rolePersona})
			personaInserted = true
		}
		if block != nil {
			block.questionIdx = len(msgs)
		}
		if h.compactReview && m.Role == "user" {
			historyUsers = append(historyUsers, len(msgs))
		}
		if h.projectWorking == researchSourceAliases && h.historyCompactThroughSeq > 0 {
			if m.Role == "assistant" && seq <= h.historyCompactThroughSeq+1 {
				m.Content = compactHistoricalResearchAssistant(m.Content)
			} else if m.Role == "user" && seq <= h.historyCompactThroughSeq {
				compactHistoryUsers = append(compactHistoryUsers, len(msgs))
			}
		}
		msgs = append(msgs, m)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, "", err
	}
	rows.Close()
	if h.imported != nil {
		msgs = append(msgs, *h.imported)
	}
	if h.researchView != "" && h.projectWorking != researchSourceAliases {
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: h.researchView})
	}
	current := historySourceBlock{start: len(msgs)}
	if userData != "" {
		msgs, err = appendHistorySources(msgs, userData, v2, document, "current", h.projectWorking != noWorkingHistory, &current)
		if err != nil {
			return nil, "", err
		}
	}
	if h.rolePersona != "" && !personaInserted {
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: rolePersonaPrefix + h.rolePersona})
		personaInserted = true
	}
	if h.researchView != "" && h.projectWorking == researchSourceAliases {
		// In append-only research timeline mode, keep the volatile research state
		// projection at the tail immediately before the current user question so
		// all newly added delta sources enter the stable cached prefix.
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: h.researchView})
	}
	var question string
	if err = tx.QueryRowContext(ctx, `SELECT content FROM coreb_messages WHERE project_id=$1 AND conversation_id=$2 AND seq=$3 AND role='user'`, p, conversation, userSeq).Scan(&question); err != nil {
		return nil, "", err
	}
	msgs = append(msgs, agentruntime.Message{Role: "user", Content: question})
	if h.projectWorking != noWorkingHistory {
		var remap map[int]int
		msgs, remap = projectWorkingHistoryRemap(msgs, blocks, current, h.projectWorking)
		if h.compactReview {
			mapped := make([]int, 0, len(historyUsers))
			for _, index := range historyUsers {
				if moved, ok := remap[index]; ok {
					mapped = append(mapped, moved)
				}
			}
			historyUsers = mapped
		}
		if len(compactHistoryUsers) > 0 {
			for _, index := range compactHistoryUsers {
				if moved, ok := remap[index]; ok && moved >= 0 && moved < len(msgs) && msgs[moved].Role == "user" {
					msgs[moved].Content = compactHistoricalResearchUser(msgs[moved].Content)
				}
			}
		}
	}
	if h.compactReview {
		// Run after the working-history projection: indices then refer to the
		// messages the model actually receives, and the excerpt is computed on
		// that projection rather than on bytes that are about to be replaced.
		compactReviewQuestions(msgs, historyUsers, question, h.measureReviewTokens, h.excerptView)
	}
	raw, err := json.Marshal(msgs)
	if err != nil {
		return nil, "", err
	}
	if budget < 1 || len(raw) > budget {
		return nil, "", errors.New("effective conversation input exceeds pinned budget")
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

func appendSourceData(messages []agentruntime.Message, data string, v2 bool, omitImported bool) ([]agentruntime.Message, error) {
	if !v2 {
		return append(messages, agentruntime.Message{Role: "user", Content: data}), nil
	}
	var sources []json.RawMessage
	if err := json.Unmarshal([]byte(data), &sources); err != nil {
		return nil, err
	}
	for _, source := range sources {
		if omitImported {
			var ref struct {
				History *historicalOrigin `json:"historical_origin"`
			}
			if err := json.Unmarshal(source, &ref); err != nil {
				return nil, err
			}
			if ref.History != nil {
				continue
			}
		}
		messages = append(messages, agentruntime.Message{Role: "user", Content: string(source)})
	}
	return messages, nil
}

func appendTurnSources(msgs []agentruntime.Message, data string, v2, document bool, scope string) ([]agentruntime.Message, error) {
	return appendHistorySources(msgs, data, v2, document, scope, false, nil)
}

// Only the application supplies the fixed pins. Keep them alongside the display
// messages so profiles can vary their source encoding without changing identity.
func appendHistorySources(msgs []agentruntime.Message, data string, v2, document bool, scope string, capture bool, block *historySourceBlock) ([]agentruntime.Message, error) {
	if capture && v2 {
		block.start = len(msgs)
		if err := json.Unmarshal([]byte(data), &block.sources); err != nil {
			return nil, err
		}
	}
	if !document {
		return appendSourceData(msgs, data, v2, scope == "historical")
	}
	var pins []citation
	if capture && v2 {
		pins = block.sources
	} else {
		if err := json.Unmarshal([]byte(data), &pins); err != nil {
			return nil, err
		}
	}
	for _, src := range pins {
		if src.Historical != nil {
			if scope == "historical" {
				continue
			}
			raw, err := json.Marshal(struct {
				Scope string `json:"source_scope"`
				citation
			}{"historical_reference", src})
			if err != nil {
				return nil, err
			}
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: string(raw)})
			continue
		}
		var index int
		if scope == "current" {
			index = src.Citation
		}
		raw, err := json.Marshal(struct {
			Scope          string                    `json:"source_scope"`
			Citation       int                       `json:"citation_index,omitempty"`
			Kind           string                    `json:"kind,omitempty"`
			ID             int64                     `json:"id,string,omitempty"`
			Version        int64                     `json:"version,omitempty"`
			OriginalSHA256 string                    `json:"original_sha256,omitempty"`
			Range          *contextmanager.ByteRange `json:"byte_range,omitempty"`
			Title          string                    `json:"title"`
			Content        string                    `json:"content"`
		}{scope, index, src.Kind, src.ID, src.Version, src.OriginalSHA256, src.Range, src.Name, src.Content})
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: string(raw)})
	}
	return msgs, nil
}

// appendLegacyDocumentTurnSources renders the pre-P0-4 four-field document
// envelope strictly for verifying historical stored invocations without breaking
// backward compatibility.
func appendLegacyDocumentTurnSources(data string) ([]agentruntime.Message, error) {
	var pins []citation
	if err := json.Unmarshal([]byte(data), &pins); err != nil {
		return nil, err
	}
	msgs := make([]agentruntime.Message, 0, len(pins))
	for _, src := range pins {
		if src.Historical != nil {
			raw, err := json.Marshal(struct {
				Scope string `json:"source_scope"`
				citation
			}{"historical_reference", src})
			if err != nil {
				return nil, err
			}
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: string(raw)})
			continue
		}
		raw, err := json.Marshal(struct {
			Scope    string `json:"source_scope"`
			Citation int    `json:"citation_index,omitempty"`
			Title    string `json:"title"`
			Content  string `json:"content"`
		}{"current", src.Citation, src.Name, src.Content})
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: string(raw)})
	}
	return msgs, nil
}
