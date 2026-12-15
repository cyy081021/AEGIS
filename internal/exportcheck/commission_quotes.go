package exportcheck

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

// DeliveryQuote compares a literal from the answer with the bytes of one
// already cited input. It is neither a new citation nor a semantic verdict.
type DeliveryQuote struct {
	Citation int                       `json:"citation_index"`
	Text     string                    `json:"text"`
	Match    string                    `json:"match"`
	Range    *contextmanager.ByteRange `json:"range,omitempty"`
}

// Only explicit, adjacent #N「text」 markers have an unambiguous attachment.
// No normalization, inferred numbers, cross-file search or ellipsis expansion.
var quotedOriginal = regexp.MustCompile(`#([1-9][0-9]*)「([^「」\r\n]+)」`)

func (d *CommissionDelivery) collectQuotes(summary string) bool {
	byCitation := make(map[int]*DeliveryInput)
	for i := range d.Inputs {
		for _, id := range d.Inputs[i].CitedIndices {
			byCitation[id] = &d.Inputs[i]
		}
	}
	found := false
	for _, part := range quotedOriginal.FindAllStringSubmatch(summary, -1) {
		id, err := strconv.Atoi(part[1])
		item := byCitation[id]
		if err != nil || item == nil || strings.TrimSpace(part[2]) == "" {
			continue
		}
		item.QuoteChecks = append(item.QuoteChecks, DeliveryQuote{Citation: id, Text: part[2], Match: "unavailable"})
		found = true
	}
	return found
}

func (d *CommissionDelivery) locateQuotes(r run, sources []contextmanager.ResearchCitation) {
	for _, src := range sources {
		s := src.Source
		if s.Kind != "artifact" || s.Optional || s.ByteLength < 1 || s.ByteLength != int64(len(s.Content)) ||
			workflow.SHA256(s.Content) != s.OriginalSHA256 {
			continue
		}
		for _, item := range d.Inputs {
			if len(item.QuoteChecks) == 0 || !r.matchesDocumentPin(item.CorpusEntry, s.FixedSourceV2, s.ByteLength) {
				continue
			}
			for i := range item.QuoteChecks {
				q := &item.QuoteChecks[i]
				if q.Citation != src.Index {
					continue
				}
				start := strings.Index(s.Content, q.Text)
				switch {
				case start < 0:
					q.Match = "absent"
				case strings.Contains(s.Content[start+1:], q.Text): // Includes overlapping occurrences.
					q.Match = "multiple"
				default:
					q.Match = "unique"
					q.Range = &contextmanager.ByteRange{Start: int64(start), End: int64(start + len(q.Text))}
				}
			}
		}
	}
}

func (s *Service) checkDeliveryQuotes(ctx context.Context, tx *sql.Tx, r run, brief *ReviewBrief) error {
	draft := brief.Draft
	if draft == nil || len(r.Invocations) == 0 || !brief.Delivery.collectQuotes(draft.Summary) {
		return nil
	}
	last := r.Invocations[len(r.Invocations)-1]
	sources, err := s.Conversation.DeliveredFixedCitations(ctx, tx, r.project, last.conversation(r.ConversationID), draft.InvocationID, draft.SnapshotID)
	if err != nil {
		if unavailableReviewSource(err) {
			return nil // The old answer is still readable, with no asserted match.
		}
		return err
	}
	brief.Delivery.locateQuotes(r, sources)
	return nil
}

func (q DeliveryQuote) description() string {
	switch q.Match {
	case "absent":
		return "在该原文中未找到连续相同的文字"
	case "multiple":
		return "原文有多处相同文字，无法唯一定位"
	case "unique":
		if q.Range != nil {
			return fmt.Sprintf("原文有一处相同文字，字节 [%d, %d)", q.Range.Start, q.Range.End)
		}
	}
	return "未能核对该版本的原文"
}
