package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type sourceChoice struct {
	Ordinal        int                       `json:"snapshot_ordinal"`
	Citation       int                       `json:"citation_index,omitempty"`
	Required       bool                      `json:"required"`
	Role           string                    `json:"role"`
	Representation string                    `json:"representation"`
	Original       *contextmanager.ByteRange `json:"original_range,omitempty"`
	Retained       *contextmanager.ByteRange `json:"retained_range,omitempty"`
	OriginalSHA    string                    `json:"original_excerpt_sha256,omitempty"`
	RetainedSHA    string                    `json:"retained_excerpt_sha256,omitempty"`
	OriginalBytes  int                       `json:"original_excerpt_bytes"`
	RetainedBytes  int                       `json:"retained_excerpt_bytes"`
	Status         string                    `json:"status"`
}
type citation struct {
	Ordinal  int `json:"snapshot_ordinal"`
	Citation int `json:"citation_index"`
	contextmanager.ResolvedFixedSource
	Historical                     *historicalOrigin `json:"historical_origin,omitempty"`
	SignedReferenceGrantGeneration int64             `json:"signed_reference_grant_generation,omitempty"`
}

func selectFixed(sources []contextmanager.ResolvedFixedSource, limits map[int]int) ([]citation, []sourceChoice) {
	selected := []citation{}
	plan := make([]sourceChoice, 0, len(sources))
	for i, src := range sources {
		choice := sourceChoice{Ordinal: i + 1, Required: !src.Optional, Role: src.Role, Representation: src.Representation,
			Original: src.Range, OriginalSHA: src.ExcerptSHA256, OriginalBytes: len(src.Content), Status: "selected"}
		n, limited := limits[i]
		if src.Optional && limited && n == 0 {
			choice.Status = "omitted_optional_budget"
		} else {
			if src.Optional && limited && n > 0 && n < len(src.Content) && src.Range != nil && utf8.RuneStart(src.Content[n]) {
				src.Content = src.Content[:n]
				src.Range = &contextmanager.ByteRange{Start: src.Range.Start, End: src.Range.Start + int64(n)}
				src.ExcerptSHA256 = requestHash([]byte(src.Content))
				choice.Status = "shortened_optional_budget"
			}
			choice.RetainedSHA = src.ExcerptSHA256
			choice.Citation = len(selected) + 1
			choice.Retained = src.Range
			choice.RetainedBytes = len(src.Content)
			selected = append(selected, citation{Ordinal: i + 1, Citation: choice.Citation, ResolvedFixedSource: src})
		}
		plan = append(plan, choice)
	}
	return selected, plan
}

// A bounded sequence of valid UTF-8 prefix sizes. Token counts can change at a
// text boundary, so every candidate is tested using the complete rendered input.
func optionalPrefixes(src contextmanager.ResolvedFixedSource) []int {
	if !src.Optional || src.Range == nil || (src.Representation != "original_excerpt" && src.Representation != "converted_text") || len(src.Content) < 2 {
		return nil
	}
	_, first := utf8.DecodeRuneInString(src.Content)
	var sizes []int
	for _, n := range []int{len(src.Content) / 2, len(src.Content) / 4, len(src.Content) / 8, first} {
		for n > 0 && n < len(src.Content) && !utf8.RuneStart(src.Content[n]) {
			n--
		}
		if n > 0 && n < len(src.Content) && (len(sizes) == 0 || n < sizes[len(sizes)-1]) {
			sizes = append(sizes, n)
		}
	}
	return sizes
}

type prepared struct {
	history               *historyComparison
	documentCountExact    bool
	researchView          string
	prompt                string
	messages              []byte
	inputHash, data, refs string
	count                 int
	capacity, plan        any
	status, state         string
}

func (p prepared) effectivePrompt(fallback string) string {
	if p.prompt != "" {
		return p.prompt
	}
	return fallback
}

func (s Store) prepareTurn(ctx context.Context, tx *sql.Tx, p, conv, seq int64, m Manifest, b boundTurn) (prepared, error) {
	result := prepared{state: "accepted", count: len(b.Sources), data: b.Data}
	if m.ContractVersion == 1 {
		if b.HistorySummaryVersion != 0 || b.HistoryGrantID != 0 {
			return result, platform.ErrInvalid
		}
		_, refs, e := digest(b.Sources)
		if e != nil {
			return result, e
		}
		result.refs = string(refs)
		result.messages, result.inputHash, e = prepareMessages(ctx, tx, p, conv, seq, b.System, b.Data, b.Budget, false, historySelection{})
		if e != nil {
			return result, platform.ErrInvalid
		}
		if b.Provider == "local" && s.Capacity != nil {
			var sourceData struct {
				Sources []struct{ Provenance map[string]any }
			}
			if e = json.Unmarshal([]byte(b.Data), &sourceData); e != nil {
				return result, e
			}
			for _, src := range sourceData.Sources {
				if src.Provenance["content_omitted"] != nil {
					// Name the source: without it the operator only learns that
					// "something" was too large, and every rerun is another guess.
					log.Printf("coreb admission: source omitted (%v) label=%v provenance=%v",
						src.Provenance["content_omitted"], src.Provenance["filename"], src.Provenance)
					result.status = "profile_byte_limit"
					result.state = "input_rejected"
					return result, nil
				}
			}
			r, err := s.Capacity.Check(ctx, result.messages)
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			result.status = "prepared"
			if err == nil || errors.Is(err, modelcapacity.ErrBudgetExceeded) || errors.Is(err, modelcapacity.ErrInputTooLarge) {
				data, err := json.Marshal(r)
				if err != nil {
					return result, err
				}
				result.capacity = string(data)
			}
			if err != nil {
				result.state = "input_rejected"
				result.status = "counter_unavailable"
				if errors.Is(err, modelcapacity.ErrBudgetExceeded) {
					result.status = "budget_exceeded"
				} else if errors.Is(err, modelcapacity.ErrInputTooLarge) {
					result.status = "profile_byte_limit"
				}
			}
		}
		return result, nil
	}
	var window documentWindowPolicy
	if contextWindowApplies(m.Contracts) && b.SignedReferenceGrant == 0 {
		if seq == 1 {
			window = documentWindowPolicy{Version: documentTokenPolicy, ConfiguredTokens: defaultDocumentWindowTokens}
		} else {
			pinned, err := readDocumentWindow(ctx, tx, p, conv)
			if err != nil {
				return result, err
			}
			window = pinned
		}
	}
	counter := s.capacityFor(b.Provider)
	h, err := s.selectHistory(ctx, tx, p, conv, seq, b)
	if err != nil {
		return result, err
	}
	fixed := h.selected.withSources(b.Fixed)
	if len(fixed) > contextmanager.MaxFixedSources {
		return result, platform.Reason(platform.ErrInvalid, "history_source_count_exceeded")
	}
	// The exporter profile uses turn-local citations. Keep the raw C.2 summary,
	// cross-conversation import, and legacy/other profile paths as pinned.
	if m.Contracts != nil && agentruntime.IsFixedResearchResult(m.Contracts.Result.Key) && h.local == nil && h.imported == nil {
		h.projectWorking = exporterTaskAndDraftAliases
	}
	if b.ResearchState != nil {
		h.projectWorking = researchSourceAliases
	}
	effectiveSystem := b.System
	if b.ResearchState != nil && m.Contracts != nil &&
		m.Contracts.Result.Key == agentruntime.ResearchStep && m.Contracts.Profile.Version >= 7 {
		if shared, persona, ok := splitSharedResearchSystem(b.System); ok {
			effectiveSystem = shared
			h.rolePersona = persona
		}
	}
	if b.ProgressiveFeedback {
		h.projectWorking = exactSourceAliases
	}
	if h.projectWorking != noWorkingHistory {
		var after int64
		if h.local != nil {
			after = h.local.ThroughSeq
		}
		if err := s.verifyWorkingHistoryParents(ctx, tx, p, conv, seq, after); err != nil {
			return result, err
		}
	}
	evaluate := func(limits map[int]int, working historySelection) (prepared, error) {
		result := prepared{state: "accepted"}
		selected, plan := selectFixed(fixed, limits)
		h.selected.annotate(selected, len(b.Fixed))
		data, e := json.Marshal(selected)
		if e != nil {
			return result, e
		}
		result.data = string(data)
		result.count = len(selected)
		if b.ResearchState != nil {
			sources := make([]contextmanager.ResearchCitation, 0, len(selected))
			for _, src := range selected {
				sources = append(sources, contextmanager.ResearchCitation{Index: src.Citation, Source: src.ResolvedFixedSource})
			}
			view, err := contextmanager.RenderResearchState(p, *b.ResearchState, sources)
			if err != nil {
				// RenderResearchState reports six different refusals: an identity
				// mismatch, an invalid section, an ambiguous citation, an execution
				// mismatch, a malformed retained excerpt, and an observation that
				// selection dropped. Collapsing them all into one reason left an
				// operator unable to tell which, so the cause goes to the log.
				log.Printf("research state render refused: %v (sources=%d observations=%d)",
					err, len(sources), len(b.ResearchState.Observations))
				return result, platform.Reason(platform.ErrConflict, "research_state_sources_unavailable")
			}
			working.researchView = string(view)
			working.historyCompactThroughSeq = b.ResearchState.HistoryCompactedThroughSeq
			result.researchView = working.researchView
		}
		// The ledger holds source identity/lineage; the exact bytes occur in effective_messages.
		for i := range selected {
			selected[i].Content = ""
			if selected[i].SignedReference != nil {
				selected[i].SignedReferenceGrantGeneration = b.SignedReferenceGrant
			}
		}
		refs, e := json.Marshal(selected)
		if e != nil {
			return result, e
		}
		result.refs = string(refs)
		planJSON, e := json.Marshal(plan)
		if e != nil {
			return result, e
		}
		result.plan = string(planJSON)
		result.prompt = effectiveSystem
		result.messages, result.inputHash, e = prepareMessages(ctx, tx, p, conv, seq, effectiveSystem, result.data, 2<<20, true, working, b.Document)
		if e != nil {
			// Keep the cause. Replacing it with a bare ErrInvalid left the operator
			// with "invalid input" and no way to tell a bad binding from a size
			// limit, which is how a run once died with no explanation.
			return result, fmt.Errorf("prepare messages: %w", e)
		}
		// The project's declared byte cap remains an independent resource limit.
		if len(result.messages) > b.Budget {
			result.status = "profile_byte_limit"
			result.state = "input_rejected"
			return result, nil
		}
		result.status = "prepared"
		if counter == nil {
			result.status = "counter_unavailable"
		} else if counter.Digest() != m.CapacitySHA {
			result.status = "deployment_changed"
		} else {
			r, err := counter.Check(ctx, result.messages)
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if err == nil || errors.Is(err, modelcapacity.ErrBudgetExceeded) || errors.Is(err, modelcapacity.ErrInputTooLarge) {
				report, e := json.Marshal(r)
				if e != nil {
					return result, e
				}
				result.capacity = string(report)
				result.documentCountExact = window.Version == documentTokenPolicy && r.CountMode == "exact"
			}
			switch {
			case err == nil && b.FeedbackTokenBudget > 0 && r.InputTokens+r.OutputReserve > b.FeedbackTokenBudget:
				result.status = "budget_exceeded"
			case err == nil && window.supported() &&
				measureDocumentWindow(window, r, len(result.messages), b.Budget).exceedsTokens(r):
				result.status = "budget_exceeded"
			case errors.Is(err, modelcapacity.ErrBudgetExceeded):
				result.status = "budget_exceeded"
			case errors.Is(err, modelcapacity.ErrInputTooLarge):
				result.status = "profile_byte_limit"
			case err != nil:
				result.status = "counter_unavailable"
				result.capacity = nil
			}
		}
		if result.status != "prepared" {
			result.state = "input_rejected"
		}
		return result, nil
	}

	v, err := chooseOptional(fixed, func(limits map[int]int) (prepared, error) {
		return evaluate(limits, h)
	})
	if err != nil {
		return v, err
	}
	// Preserve inputs already admitted by the existing capacity and optional-
	// source policy. Try a lossless history view when a new v2 conversation
	// (including a research step or worker) or a legacy document review is over
	// budget. The candidate changes only the historical user-question rendering.
	if isOverBudget(v) && historyExcerptEligible(window, m.Contracts, b, h, seq) {
		if err := s.verifyWorkingHistoryParents(ctx, tx, p, conv, seq, 0); err != nil {
			return v, err
		}
		view := h
		view.compactReview = true
		view.excerptView = historyExcerptTag(m.Contracts.Result.Key)
		// With an exact preflight the two fully rendered inputs are compared
		// by Token count. Byte transport checks stay independent.
		view.measureReviewTokens = v.documentCountExact && v.status == "budget_exceeded"
		shorter, err := chooseOptional(fixed, func(limits map[int]int) (prepared, error) {
			return evaluate(limits, view)
		})
		if err != nil {
			return v, err
		}
		if use, comparison := window.preferHistoryView(v, shorter); use {
			v = shorter
			if report, ok := v.capacity.(string); ok {
				v.capacity, err = markReviewHistory(report, comparison, view.excerptView)
				if err != nil {
					return v, err
				}
			}
		}
	}
	if window.supported() {
		if err := saveDocumentWindow(&v, window, b.Budget); err != nil {
			return v, err
		}
	}
	historyInput := v
	h.researchView = v.researchView
	if agentruntime.IsCloudProvider(b.Provider) {
		// The existing comparison reports native token counts only.
		s.Capacity = nil
		historyInput.capacity = nil
	}
	v.history, err = s.compareHistory(ctx, tx, p, conv, seq, b, h, historyInput)
	return v, err
}

func isOverBudget(v prepared) bool {
	return v.status == "budget_exceeded" || v.status == "profile_byte_limit"
}
func chooseOptional(sources []contextmanager.ResolvedFixedSource, evaluate func(map[int]int) (prepared, error)) (prepared, error) {
	all, err := evaluate(nil)
	if err != nil || !isOverBudget(all) {
		return all, err
	}
	limits := map[int]int{}
	for i, src := range sources {
		if src.Optional {
			limits[i] = 0
		}
	}
	if len(limits) == 0 {
		return all, nil
	}
	best, err := evaluate(limits)
	if err != nil || best.state != "accepted" {
		return best, err
	}
	// At most one whole and four prefix probes per optional source (16 sources
	// total). Never guess BPE counts or remove a higher-priority retained span.
	for i, src := range sources {
		if !src.Optional {
			continue
		}
		delete(limits, i)
		v, err := evaluate(limits)
		if err != nil {
			return v, err
		}
		if v.state == "accepted" {
			best = v
			continue
		}
		if !isOverBudget(v) {
			return v, nil
		}
		limits[i] = 0
		for _, n := range optionalPrefixes(src) {
			limits[i] = n
			v, err = evaluate(limits)
			if err != nil {
				return v, err
			}
			if v.state == "accepted" {
				best = v
				break
			}
			if !isOverBudget(v) {
				return v, nil
			}
			limits[i] = 0
		}
	}
	return best, nil
}

func (s Store) admitInvocation(ctx context.Context, tx *sql.Tx, p, conv, seq int64, key, fp string, m Manifest, b boundTurn, actorGen, modelGen, capGen int64) (int64, string, error) {
	v, err := s.prepareTurn(ctx, tx, p, conv, seq, m, b)
	if err != nil {
		return 0, "", err
	}
	var id int64
	var resultUse string
	if b.SignedReferenceGrant != 0 {
		resultUse = signedResultUse
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO coreb_invocations(
        project_id,conversation_id,request_key,fingerprint,user_seq,source_count,source_refs,state,context_digest,provider,model,prompt,user_data,
        effective_messages,input_sha256,actor_generation,model_generation,grant_generation,capacity,capacity_status,budget_plan,finished_at,result_use_contract)
        VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,NULLIF($20,''),$21,
            CASE WHEN $8='input_rejected' THEN clock_timestamp() END,NULLIF($22,'')) RETURNING id`, p, conv, key, fp, seq, v.count, v.refs, v.state, b.Digest, b.Provider, b.Model, v.effectivePrompt(b.System), v.data,
		string(v.messages), v.inputHash, actorGen, modelGen, capGen, v.capacity, v.status, v.plan, resultUse).Scan(&id)
	if err != nil {
		return 0, "", err
	}
	if m.ContractVersion == 2 {
		if err = recordInvocationHistoryUse(ctx, tx, p, conv, seq, id, b.HistoryGrantID); err != nil {
			return 0, "", err
		}
	}
	if err = recordHistory(ctx, tx, p, conv, id, v.history); err != nil {
		return 0, "", err
	}
	if v.state == "input_rejected" {
		if err = platform.Audit(ctx, tx, p, "coreb.invocation."+v.status, id); err != nil {
			return 0, "", err
		}
	}
	return id, v.state, nil
}
