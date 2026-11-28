package coreb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const confirmedRangesMode = "confirmed-ranges@1"

func feedbackReadSourceError(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return platform.Reason(platform.ErrConflict, "feedback_original_missing")
	}
	if errors.Is(err, artifact.ErrIntegrity) {
		return platform.Reason(platform.ErrConflict, "feedback_source_integrity")
	}
	return err
}

type FeedbackReadConfirmation struct {
	Invocation int64                   `json:"proposal_invocation_id"`
	Ranges     []FeedbackRangeApproval `json:"ranges"`
}

type FeedbackRangeApproval struct {
	Handle  string `json:"handle"`
	Version int64  `json:"version"`
	SHA256  string `json:"original_sha256"`
	Start   *int64 `json:"start"`
	End     *int64 `json:"end"`
}

type confirmedFeedbackRange struct {
	Handle   string                       `json:"handle"`
	Citation int                          `json:"citation_index"`
	Source   contextmanager.FixedSourceV2 `json:"source"`
	State    string                       `json:"content_state"`
}

type feedbackSourceIdentity struct {
	Kind           string
	ID, Version    int64
	SHA            string
	Representation string
}

func readIdentity(pin contextmanager.ResolvedFixedSource) feedbackSourceIdentity {
	return feedbackSourceIdentity{pin.Kind, pin.ID, pin.Version, pin.OriginalSHA256, pin.Representation}
}

func progressiveCandidates(catalog, read []contextmanager.ResolvedFixedSource) ([]feedbackCandidate, error) {
	items := make([]feedbackCandidate, len(catalog))
	index := make(map[feedbackSourceIdentity]int, len(catalog))
	for i, pin := range catalog {
		key := readIdentity(pin)
		if _, exists := index[key]; exists {
			return nil, platform.Reason(platform.ErrInvalid, "feedback_ambiguous_catalog_source")
		}
		index[key] = i
		item := feedbackCandidate{Handle: fmt.Sprintf("h%d", i+1), Title: pin.Name, Version: pin.Version, Kind: pin.Kind,
			Source: &pin.FixedSourceV2, OriginalBytes: &pin.ByteLength, Availability: "bounded_range", Delivery: "none"}
		if pin.Representation == "metadata" {
			item.Availability = "locator_only"
		}
		items[i] = item
	}
	covered := make([][]contextmanager.ByteRange, len(catalog))
	for _, pin := range read {
		i, found := index[readIdentity(pin)]
		if !found || pin.Optional || pin.Range == nil || catalog[i].Range == nil ||
			pin.Range.Start < catalog[i].Range.Start || pin.Range.End > catalog[i].Range.End {
			return nil, platform.Reason(platform.ErrInvalid, "feedback_source_outside_catalog")
		}
		covered[i] = append(covered[i], *pin.Range)
	}
	for i, ranges := range covered {
		if len(ranges) == 0 {
			continue
		}
		slices.SortFunc(ranges, func(a, b contextmanager.ByteRange) int {
			if a.Start < b.Start {
				return -1
			}
			if a.Start > b.Start {
				return 1
			}
			return 0
		})
		var total int64
		var priorEnd int64
		for j, span := range ranges {
			if j > 0 && span.Start < priorEnd {
				return nil, platform.Reason(platform.ErrConflict, "feedback_read_already_covered")
			}
			total += span.End - span.Start
			priorEnd = span.End
		}
		items[i].Delivery = "partial"
		items[i].Covered = ranges
		if total == catalog[i].Range.End-catalog[i].Range.Start {
			items[i].Delivery, items[i].Read = "complete", true
		}
	}
	return items, nil
}

func approvedFeedbackSource(catalog contextmanager.ResolvedFixedSource, q FeedbackRangeApproval) (contextmanager.ResolvedFixedSource, error) {
	if catalog.Version != q.Version || catalog.OriginalSHA256 != q.SHA256 {
		return catalog, platform.Reason(platform.ErrConflict, "feedback_source_identity_mismatch")
	}
	if catalog.Range == nil || catalog.Representation == "metadata" {
		return catalog, platform.Reason(platform.ErrInvalid, "feedback_locator_only")
	}
	if q.Start == nil || q.End == nil || *q.Start < catalog.Range.Start || *q.End > catalog.Range.End || *q.End <= *q.Start {
		return catalog, platform.Reason(platform.ErrInvalid, "feedback_read_outside_catalog")
	}
	start, end := *q.Start-catalog.Range.Start, *q.End-catalog.Range.Start
	if end > int64(len(catalog.Content)) || !utf8.RuneStart(catalog.Content[start]) ||
		(end < int64(len(catalog.Content)) && !utf8.RuneStart(catalog.Content[end])) {
		return catalog, platform.Reason(platform.ErrInvalid, "feedback_read_splits_utf8")
	}
	catalog.Content = catalog.Content[start:end]
	catalog.Range = &contextmanager.ByteRange{Start: *q.Start, End: *q.End}
	catalog.ExcerptSHA256 = requestHash([]byte(catalog.Content))
	catalog.Origin = "explicit"
	return catalog, nil
}

func (s Store) confirmFeedbackRanges(ctx context.Context, tx *sql.Tx, p, invocation int64, step agentruntime.DocumentStep,
	catalog, current contextmanager.FixedSnapshot, items []feedbackCandidate, remaining int, confirm *FeedbackReadConfirmation,
) (int64, []feedbackCandidate, feedbackTool, error) {
	out := feedbackTool{Request: step, Status: "ok"}
	if confirm == nil {
		return 0, nil, out, platform.Reason(platform.ErrConflict, "feedback_read_confirmation_required")
	}
	if confirm.Invocation != invocation {
		return 0, nil, out, platform.Reason(platform.ErrConflict, "feedback_proposal_changed")
	}
	if len(confirm.Ranges) < 1 || len(confirm.Ranges) > len(step.Handles) || len(confirm.Ranges) > remaining ||
		len(current.TypedSources)+len(confirm.Ranges) > 16 {
		return 0, nil, out, platform.Reason(platform.ErrInvalid, "feedback_confirmation_bounds")
	}
	chosen := make(map[string]bool, len(confirm.Ranges))
	roles := make(map[string]bool, len(current.TypedSources))
	pins := make([]contextmanager.FixedSourceV2, 0, len(current.TypedSources)+len(confirm.Ranges))
	for _, item := range current.TypedSources {
		pins = append(pins, item.FixedSourceV2)
		roles[item.Role] = true
	}
	all := append([]contextmanager.ResolvedFixedSource(nil), current.TypedSources...)
	for _, read := range confirm.Ranges {
		if chosen[read.Handle] || !slices.Contains(step.Handles, read.Handle) {
			return 0, nil, out, platform.Reason(platform.ErrInvalid, "feedback_unproposed_handle")
		}
		i := slices.IndexFunc(items, func(item feedbackCandidate) bool { return item.Handle == read.Handle })
		if i < 0 {
			return 0, nil, out, platform.Reason(platform.ErrInvalid, "feedback_unknown_handle")
		}
		selected, err := approvedFeedbackSource(catalog.TypedSources[i], read)
		if err != nil {
			return 0, nil, out, err
		}
		for suffix := len(pins) + 1; ; suffix++ {
			selected.Role = fmt.Sprintf("feedback-range-%d", suffix)
			if !roles[selected.Role] {
				break
			}
		}
		chosen[read.Handle], roles[selected.Role] = true, true
		pins = append(pins, selected.FixedSourceV2)
		all = append(all, selected)
		out.Reads = append(out.Reads, read.Handle)
		out.Confirmed = append(out.Confirmed, confirmedFeedbackRange{read.Handle, len(pins), selected.FixedSourceV2, "prepared"})
	}
	items, err := progressiveCandidates(catalog.TypedSources, all)
	if err != nil {
		return 0, nil, out, err
	}
	frozen, err := contextmanager.FreezeV2(ctx, tx, p, contextmanager.PinRequestV2{
		ContractVersion: 2, Search: current.Search, Sources: pins,
	}, s.Blobs)
	if err != nil {
		return 0, nil, out, feedbackReadSourceError(err)
	}
	out.Cost = len(confirm.Ranges)
	return frozen.ID, items, out, nil
}
