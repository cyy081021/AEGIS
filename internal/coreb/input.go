package coreb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func prepareMessages(ctx context.Context, tx *sql.Tx, p, conversation, userSeq int64, system, userData string, budget int) ([]byte, string, error) {
	msgs := []agentruntime.Message{{Role: "system", Content: system}}
	rows, err := tx.QueryContext(ctx, `SELECT m.role,m.content,coalesce(i.user_data,'') FROM coreb_messages m
 LEFT JOIN coreb_invocations i ON(i.project_id,i.conversation_id,i.user_seq)=(m.project_id,m.conversation_id,m.seq)
 WHERE m.project_id=$1 AND m.conversation_id=$2 AND m.seq<$3 ORDER BY m.seq`, p, conversation, userSeq)
	if err != nil {
		return nil, "", err
	}
	for rows.Next() {
		var m agentruntime.Message
		var sourceData string
		if err = rows.Scan(&m.Role, &m.Content, &sourceData); err != nil {
			rows.Close()
			return nil, "", err
		}
		if sourceData != "" {
			// Historical citation numbers resolve against that turn's fixed source list.
			msgs = append(msgs, agentruntime.Message{Role: "user", Content: sourceData})
		}
		msgs = append(msgs, m)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, "", err
	}
	rows.Close()
	if userData != "" {
		msgs = append(msgs, agentruntime.Message{Role: "user", Content: userData})
	}
	var question string
	if err = tx.QueryRowContext(ctx, `SELECT content FROM coreb_messages WHERE project_id=$1 AND conversation_id=$2 AND seq=$3 AND role='user'`, p, conversation, userSeq).Scan(&question); err != nil {
		return nil, "", err
	}
	msgs = append(msgs, agentruntime.Message{Role: "user", Content: question})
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
