package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const SelectionStrategy = "llm_semantic_v1"
const selectionPacking = "g8-ranked-passages@2"
const legacySelectionPacking = "g8-ranked-passages@1"
const fixedSelectionPacking = "fixed-explicit-passages@1"

const selectionMaxBytes = 4096
const selectionMaxPresented = 12

//go:embed context_selection_v1.prompt.txt
var selectionPrompt string

type SelectionStart struct {
	SearchID            int64  `json:"search_id"`
	TargetManifestID    int64  `json:"target_manifest_id"`
	RequiredSnapshotID  int64  `json:"required_snapshot_id,omitempty"`
	Family              string `json:"family,omitempty"`
	FinalInputTokens    int    `json:"final_input_tokens"`
	CandidateSnapshotID int64  `json:"candidate_snapshot_id,omitempty"`
}
type rankedSpan struct {
	Material int64  `json:"material_id"`
	Rank     int    `json:"candidate_rank"`
	Edition  string `json:"edition"`
	Family   string `json:"family"`
	Language string `json:"language"`
	Start    int64  `json:"range_start"`
	End      int64  `json:"range_end"`
	SHA      string `json:"sha256"`
}
type presentedSpan struct {
	Handle   string `json:"span_handle"`
	Edition  string `json:"edition"`
	Family   string `json:"family"`
	Language string `json:"language"`
	Required bool   `json:"required"`
}
type selectionInput struct {
	SelectionStart
	Strategy      string          `json:"strategy"`
	Packing       string          `json:"packing"`
	Question      string          `json:"question"`
	Scope         json.RawMessage `json:"explicit_version_scope"`
	CandidatesSHA string          `json:"candidate_set_sha256"`
	Indexed       int             `json:"indexed_materials"`
	Unindexed     int             `json:"unindexed_materials"`
	Spans         []presentedSpan `json:"presented_spans"`
	Unread        []string        `json:"unread_spans"`
}
type SelectionReceipt struct {
	Strategy            string                      `json:"strategy"`
	Status              string                      `json:"status"`
	InvocationState     string                      `json:"invocation_state"`
	CapacityStatus      string                      `json:"capacity_status,omitempty"`
	InvocationID        int64                       `json:"invocation_id"`
	ConversationID      int64                       `json:"conversation_id"`
	CandidateSnapshotID int64                       `json:"candidate_snapshot_id"`
	SearchID            int64                       `json:"search_id"`
	CandidatesSHA       string                      `json:"candidate_set_sha256"`
	Unread              []string                    `json:"unread_spans"`
	Plan                *agentruntime.SelectionPlan `json:"plan,omitempty"`
	SnapshotID          int64                       `json:"snapshot_id,omitempty"`
	SnapshotSHA         string                      `json:"snapshot_sha256,omitempty"`
	FinalCapacity       *modelcapacity.Report       `json:"final_capacity,omitempty"`
	FinalLimit          int                         `json:"effective_final_input_limit,omitempty"`
}

// prepareSelection binds an explicit candidate snapshot or uses G8's version
// scope and the ranks recorded before its relevance gates.
func (s Store) prepareSelection(ctx context.Context, tx *sql.Tx, p int64, q CreateRequest, selector Manifest) (int64, string, error) {
	h := q.Selection
	if h.SearchID < 0 || h.CandidateSnapshotID < 0 || (h.SearchID > 0) == (h.CandidateSnapshotID > 0) ||
		h.TargetManifestID <= 0 || h.RequiredSnapshotID < 0 || h.FinalInputTokens <= 0 || len(h.Family) > 160 {
		return 0, "", platform.ErrInvalid
	}
	if h.CandidateSnapshotID > 0 && (h.RequiredSnapshotID != 0 || h.Family != "") {
		return 0, "", platform.Reason(platform.ErrInvalid, "fixed_selection_search_options")
	}
	target, err := readManifest(ctx, tx, p, h.TargetManifestID)
	if err != nil {
		return 0, "", err
	}
	if !s.selectionTarget(target) {
		return 0, "", platform.Reason(platform.ErrInvalid, "invalid_selection_target")
	}
	if h.CandidateSnapshotID > 0 {
		snapshot, err := contextmanager.LoadFixed(ctx, tx, p, h.CandidateSnapshotID, s.Blobs)
		if err != nil {
			return 0, "", err
		}
		projection, err := fixedSelectionProjection(*h, q.Message, snapshot)
		if err != nil {
			return 0, "", err
		}
		if _, err = s.bindSelectionTarget(ctx, tx, p, target, snapshot.ID); err != nil {
			return 0, "", err
		}
		data, err := json.Marshal(projection)
		return snapshot.ID, string(data), err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT s.receipt FROM semantic_searches s JOIN project_member_epochs e
		ON (e.project_id,e.actor,e.generation)=(s.project_id,s.actor,s.generation) AND e.present
		WHERE s.project_id=$1 AND s.actor=$2 AND s.id=$3`, p, platform.Actor(ctx), h.SearchID).Scan(&raw)
	if err != nil {
		return 0, "", err
	}
	var search struct {
		Policy  string          `json:"policy"`
		Query   string          `json:"query"`
		Indexed int             `json:"indexed_materials"`
		Missing int             `json:"unindexed_materials"`
		Scope   json.RawMessage `json:"scope"`
		Items   []rankedSpan    `json:"items"`
	}
	if json.Unmarshal(raw, &search) != nil || search.Policy != "g8-parallel-passages-v1" ||
		search.Query != q.Message || len(search.Scope) == 0 || string(search.Scope) == "null" {
		return 0, "", platform.Reason(platform.ErrInvalid, "selection_requires_scoped_g8_search")
	}
	required := map[int64]contextmanager.ResolvedFixedSource{}
	if h.RequiredSnapshotID > 0 {
		pinned, err := contextmanager.LoadFixed(ctx, tx, p, h.RequiredSnapshotID, s.Blobs)
		if err != nil {
			return 0, "", err
		}
		if pinned.ContractVersion != 2 {
			return 0, "", platform.ErrInvalid
		}
		for _, source := range pinned.TypedSources {
			if source.Kind != "material" || source.Optional || source.Representation != "original_excerpt" || required[source.ID].ID != 0 {
				return 0, "", platform.Reason(platform.ErrInvalid, "invalid_mandatory_span")
			}
			required[source.ID] = source
		}
	}
	projection := selectionInput{SelectionStart: *h, Strategy: SelectionStrategy, Packing: selectionPacking,
		Question: q.Message, Scope: search.Scope, CandidatesSHA: requestHash(raw), Indexed: search.Indexed, Unindexed: search.Missing,
		Spans: []presentedSpan{}, Unread: []string{}}
	candidates := []contextmanager.ResolvedFixedSource{}
	byteCount := 0
	addedRequired := 0
	// Keep required fixed excerpts ahead of the optional candidate budget. Their
	// stable handles remain their original rank, and all other ranks retain order.
	for _, mandatory := range []bool{true, false} {
		for _, hit := range search.Items {
			source, needed := required[hit.Material]
			if hit.Rank == 0 || (h.Family != "" && hit.Family != h.Family) || mandatory != needed {
				continue
			}
			handle := fmt.Sprintf("span-%d", hit.Rank)
			length := hit.End - hit.Start
			if needed {
				length = source.Range.End - source.Range.Start
			}
			if !needed && (len(candidates) >= selectionMaxPresented || length+int64(byteCount) > selectionMaxBytes) {
				projection.Unread = append(projection.Unread, handle)
				continue
			}
			if !needed {
				var name, body string
				if err = tx.QueryRowContext(ctx, `SELECT name,body FROM materials WHERE project_id=$1 AND id=$2`, p, hit.Material).Scan(&name, &body); err != nil {
					return 0, "", err
				}
				if hit.Start < 0 || hit.End <= hit.Start || hit.End > int64(len(body)) ||
					requestHash([]byte(body)) != hit.SHA || !utf8.ValidString(body[hit.Start:hit.End]) {
					return 0, "", platform.Reason(platform.ErrConflict, "candidate_content_changed")
				}
				content := body[hit.Start:hit.End]
				source = contextmanager.ResolvedFixedSource{
					Name: name, ByteLength: int64(len(body)), Content: content,
					FixedSourceV2: contextmanager.FixedSourceV2{Kind: "material", ID: hit.Material, Version: 1,
						Representation: "original_excerpt", OriginalSHA256: hit.SHA,
						Range: &contextmanager.ByteRange{Start: hit.Start, End: hit.End}, ExcerptSHA256: requestHash([]byte(content))},
				}
			} else {
				if source.OriginalSHA256 != hit.SHA {
					return 0, "", platform.Reason(platform.ErrConflict, "candidate_content_changed")
				}
				addedRequired++
			}
			byteCount += int(length)
			source.Role, source.Origin = handle, "explicit"
			candidates = append(candidates, source)
			projection.Spans = append(projection.Spans, presentedSpan{handle, hit.Edition, hit.Family, hit.Language, needed})
		}
	}
	if addedRequired != len(required) {
		return 0, "", platform.Reason(platform.ErrInvalid, "mandatory_source_not_in_scoped_candidates")
	}
	candidates, err = s.fitSelectionCandidates(ctx, selector, &projection, candidates)
	if err != nil {
		return 0, "", err
	}
	pins := make([]contextmanager.FixedSourceV2, len(candidates))
	for i, source := range candidates {
		pins[i] = source.FixedSourceV2
	}
	snapshot, err := contextmanager.FreezeV2(ctx, tx, p, contextmanager.PinRequestV2{
		ContractVersion: 2, Sources: pins, NoSources: len(pins) == 0}, s.Blobs)
	if err != nil {
		return 0, "", err
	}
	if _, err = s.bindSelectionTarget(ctx, tx, p, target, snapshot.ID); err != nil {
		return 0, "", err
	}
	b, err := json.Marshal(projection)
	return snapshot.ID, string(b), err
}

func fixedSelectionProjection(start SelectionStart, question string, fixed contextmanager.FixedSnapshot) (selectionInput, error) {
	if fixed.ContractVersion != 2 || fixed.Search != 0 || fixed.NoSources != (len(fixed.TypedSources) == 0) {
		return selectionInput{}, platform.Reason(platform.ErrInvalid, "invalid_fixed_selection_snapshot")
	}
	if len(fixed.TypedSources) > selectionMaxPresented {
		return selectionInput{}, platform.Reason(platform.ErrInvalid, "fixed_selection_candidate_limit")
	}
	projection := selectionInput{SelectionStart: start, Strategy: SelectionStrategy, Packing: fixedSelectionPacking, Question: question,
		Scope: json.RawMessage(`{"mode":"fixed_snapshot"}`), CandidatesSHA: fixed.Digest,
		Spans: make([]presentedSpan, 0, len(fixed.TypedSources)), Unread: []string{}}
	candidateBytes := 0
	for i, source := range fixed.TypedSources {
		if source.Kind != "material" || source.Version != 1 || source.Origin != "explicit" ||
			source.Representation != "original_excerpt" || source.Optional || source.Role != fmt.Sprintf("span-%d", i+1) ||
			source.Range == nil || len(source.Content) == 0 || int64(len(source.Content)) != source.Range.End-source.Range.Start {
			return selectionInput{}, platform.Reason(platform.ErrInvalid, "invalid_fixed_selection_source")
		}
		candidateBytes += len(source.Content)
		if candidateBytes > selectionMaxBytes {
			return selectionInput{}, platform.Reason(platform.ErrInvalid, "fixed_selection_candidate_limit")
		}
		// Optional=false preserves all candidates on the Selector wire. The
		// result may still omit a candidate because none is a required choice.
		projection.Spans = append(projection.Spans, presentedSpan{Handle: source.Role})
	}
	return projection, nil
}

// fitSelectionCandidates trims only whole, lowest-ranked optional candidate
// passages. The finalized projection and the admitted wire are counted anew.
func (s Store) fitSelectionCandidates(ctx context.Context, m Manifest, input *selectionInput,
	candidates []contextmanager.ResolvedFixedSource) ([]contextmanager.ResolvedFixedSource, error) {
	if s.Capacity == nil || m.CapacitySHA != s.Capacity.Digest() {
		return candidates, nil
	}
	for len(candidates) > 0 && !input.Spans[len(candidates)-1].Required {
		selected, _ := selectFixed(candidates, nil)
		data, err := json.Marshal(selected)
		if err != nil {
			return nil, err
		}
		content, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		messages, err := appendTurnSources([]agentruntime.Message{{Role: "system", Content: m.Snapshot.System}},
			string(data), true, false, "current")
		if err != nil {
			return nil, err
		}
		messages = append(messages, agentruntime.Message{Role: "user", Content: string(content)})
		raw, err := json.Marshal(messages)
		if err != nil {
			return nil, err
		}
		reduceBy := 0
		var report modelcapacity.Report
		if len(raw) <= m.Snapshot.Budget {
			report, err = s.Capacity.Check(ctx, raw)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !errors.Is(err, modelcapacity.ErrBudgetExceeded) {
				return candidates, nil
			}
			reduceBy = -report.RemainingTokens
		}
		for {
			idx := len(candidates) - 1
			input.Unread = append(input.Unread, input.Spans[idx].Handle)
			input.Spans = input.Spans[:idx]
			candidates = candidates[:idx]
			if idx+1 < len(report.Segments) {
				reduceBy -= report.Segments[idx+1].ContentTokens
			}
			if reduceBy <= 0 || idx == 0 || input.Spans[idx-1].Required {
				break
			}
		}
	}
	return candidates, nil
}

func (s Store) selectionTarget(m Manifest) bool {
	return m.Contracts != nil && m.Contracts.Result.Key == agentruntime.DocumentReview &&
		s.Capacity != nil && m.CapacitySHA == s.Capacity.Digest()
}

func (s Store) bindSelectionTarget(ctx context.Context, tx *sql.Tx, p int64, m Manifest, candidate int64) (boundTurn, error) {
	if !s.selectionTarget(m) {
		return boundTurn{}, platform.Reason(platform.ErrConflict, "selection_target_changed")
	}
	bound, err := s.bindTurn(ctx, tx, p, m, nil, candidate)
	if err != nil {
		return boundTurn{}, err
	}
	_, _, _, err = currentEpochs(ctx, tx, p, platform.Actor(ctx), bound.Capability)
	return bound, err
}

func (s Store) Selection(ctx context.Context, p, conv int64, publish bool) (SelectionReceipt, error) {
	if p <= 0 || conv <= 0 {
		return SelectionReceipt{}, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SelectionReceipt{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, p, "editor"); err != nil {
		return SelectionReceipt{}, err
	}
	res := SelectionReceipt{Strategy: SelectionStrategy, ConversationID: conv}
	var closed, capability, resultProfile string
	var input, draft []byte
	err = tx.QueryRowContext(ctx, `SELECT c.state,m.snapshot->>'capability',m.result_profile,i.id,i.state,coalesce(i.capacity_status,''),
	    b.snapshot_id,u.content,coalesce(a.content,'')
	  FROM coreb_conversations c JOIN coreb_manifests m ON (c.project_id,c.manifest_id)=(m.project_id,m.id)
	  JOIN coreb_invocations i ON (i.project_id,i.conversation_id)=(c.project_id,c.id) AND i.user_seq=1
	  JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
	  JOIN coreb_messages u ON (u.project_id,u.conversation_id,u.seq)=(c.project_id,c.id,1)
	  LEFT JOIN coreb_messages a ON (a.project_id,a.conversation_id,a.seq)=(c.project_id,c.id,2)
	  WHERE c.project_id=$1 AND c.id=$2 AND c.actor=$3 AND m.result_profile IN ($4,$5) FOR UPDATE OF c`,
		p, conv, platform.Actor(ctx), agentruntime.ContextSelection, agentruntime.ContextSelectionV2).Scan(&closed, &capability, &resultProfile,
		&res.InvocationID, &res.InvocationState, &res.CapacityStatus, &res.CandidateSnapshotID, &input, &draft)
	if err != nil {
		return res, err
	}
	if err = verifyReplayEpochs(ctx, tx, p, res.InvocationID, platform.Actor(ctx), capability); err != nil {
		return res, err
	}
	var projection selectionInput
	if json.Unmarshal(input, &projection) != nil || projection.Strategy != SelectionStrategy {
		return res, platform.ErrConflict
	}
	switch projection.Packing {
	case selectionPacking, legacySelectionPacking:
	case fixedSelectionPacking:
		if projection.CandidateSnapshotID != res.CandidateSnapshotID || projection.SearchID != 0 {
			return res, platform.ErrConflict
		}
	default:
		return res, platform.ErrConflict
	}
	res.SearchID, res.CandidatesSHA, res.Unread = projection.SearchID, projection.CandidatesSHA, projection.Unread
	var saved []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt FROM coreb_context_selection_publications WHERE project_id=$1 AND invocation_id=$2`, p, res.InvocationID).Scan(&saved)
	if err == nil {
		if err = json.Unmarshal(saved, &res); err != nil {
			return res, err
		}
		if res.SnapshotID > 0 {
			if _, err = contextmanager.LoadFixed(ctx, tx, p, res.SnapshotID, s.Blobs); err != nil {
				return res, err
			}
		}
		return res, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return res, err
	}
	res.Status = res.InvocationState
	if closed == "closed" && res.InvocationState == "succeeded" {
		res.Status = "cancelled"
	}
	if res.Status != "succeeded" {
		return res, tx.Commit()
	}
	var plan agentruntime.SelectionPlan
	if resultProfile == agentruntime.ContextSelectionV2 {
		plan, err = agentruntime.DecodeSelectionV2(draft)
	} else {
		plan, err = agentruntime.DecodeSelection(draft)
	}
	if err != nil {
		return res, err
	}
	res.Status = "selection_ready"
	res.Plan = &plan
	if !publish {
		return res, tx.Commit()
	}
	if err = s.publishSelection(ctx, tx, p, projection, &res); err != nil {
		return res, err
	}
	receipt, err := json.Marshal(res)
	if err != nil {
		return res, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO coreb_context_selection_publications(project_id,invocation_id,snapshot_id,receipt)
	  VALUES($1,$2,nullif($3,0),$4)`, p, res.InvocationID, res.SnapshotID, string(receipt)); err != nil {
		return res, err
	}
	if err = platform.Audit(ctx, tx, p, "context.selection."+res.Status, res.InvocationID); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

func (s Store) publishSelection(ctx context.Context, tx *sql.Tx, p int64, input selectionInput, res *SelectionReceipt) error {
	fixed, err := contextmanager.LoadFixed(ctx, tx, p, res.CandidateSnapshotID, s.Blobs)
	if invalidHistoryInput(err) {
		res.Status = "source_unavailable"
		return nil
	}
	if err != nil {
		return err
	}
	if input.Packing == fixedSelectionPacking && input.CandidatesSHA != fixed.Digest {
		return platform.ErrConflict
	}
	byRole := map[string]contextmanager.ResolvedFixedSource{}
	for _, source := range fixed.TypedSources {
		byRole[source.Role] = source
	}
	selected := make([]contextmanager.ResolvedFixedSource, 0, len(res.Plan.Selected))
	entries := append([]agentruntime.SelectedSpan(nil), res.Plan.Selected...)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Priority < entries[j].Priority })
	picks := map[string]bool{}
	for _, entry := range entries {
		source, ok := byRole[entry.Handle]
		if !ok {
			res.Status = "invalid_reference"
			return nil
		}
		picks[entry.Handle] = true
		selected = append(selected, source)
	}
	for _, source := range input.Spans {
		if source.Required && !picks[source.Handle] {
			res.Status = "mandatory_source_omitted"
			return nil
		}
	}
	target, err := readManifest(ctx, tx, p, input.TargetManifestID)
	if err != nil {
		return err
	}
	bound, err := s.bindSelectionTarget(ctx, tx, p, target, res.CandidateSnapshotID)
	if errors.Is(err, platform.ErrForbidden) {
		return err
	}
	if invalidHistoryInput(err) {
		res.Status = "deployment_changed"
		return nil
	}
	if err != nil {
		return err
	}
	citations, _ := selectFixed(selected, nil)
	data, err := json.Marshal(citations)
	if err != nil {
		return err
	}
	messages, err := appendTurnSources([]agentruntime.Message{{Role: "system", Content: bound.System}},
		string(data), true, true, "current")
	if err != nil {
		return err
	}
	messages = append(messages, agentruntime.Message{Role: "user", Content: input.Question})
	raw, err := json.Marshal(messages)
	if err != nil {
		return err
	}
	report, err := s.Capacity.Check(ctx, raw)
	if err != nil && !errors.Is(err, modelcapacity.ErrBudgetExceeded) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res.Status = "final_counter_unavailable"
		return nil
	}
	res.FinalCapacity = &report
	res.FinalLimit = min(input.FinalInputTokens, report.AvailableInputTokens)
	if err != nil || report.InputTokens > res.FinalLimit || len(raw) > bound.Budget {
		res.Status = "budget_exceeded"
		return nil
	}
	pins := make([]contextmanager.FixedSourceV2, 0, len(selected))
	for _, source := range selected {
		pins = append(pins, source.FixedSourceV2)
	}
	snapshot, err := contextmanager.FreezeV2(ctx, tx, p, contextmanager.PinRequestV2{ContractVersion: 2,
		Sources: pins, NoSources: len(pins) == 0}, s.Blobs)
	if err != nil {
		return err
	}
	if len(snapshot.TypedSources) != len(selected) {
		return platform.ErrConflict
	}
	for i, source := range snapshot.TypedSources {
		if source.Role != selected[i].Role || source.Content != selected[i].Content || keySource(source) != keySource(selected[i]) {
			return platform.ErrConflict
		}
	}
	res.Status, res.SnapshotID, res.SnapshotSHA = "published", snapshot.ID, snapshot.Digest
	return nil
}
