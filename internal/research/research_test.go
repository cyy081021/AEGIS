package research

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// A non-blank rationale fits at exactly 4000 UTF-8 bytes; whitespace alone
// or one extra byte must not support a named review decision.
func TestReviewRationaleByteBoundary(t *testing.T) {
	atLimit := strings.Repeat("é", 2000)
	if !validRationale(atLimit) || validRationale(atLimit+"x") || validRationale(" \t\n") {
		t.Fatal("review rationale byte or non-blank boundary changed")
	}
}

func TestSameEvidenceSetIgnoresOrderButPreservesPairs(t *testing.T) {
	left := []EvidenceSetItem{{LinkID: 2, EdgeID: 9}, {LinkID: 1, EdgeID: 7}}
	right := []EvidenceSetItem{{LinkID: 1, EdgeID: 7}, {LinkID: 2, EdgeID: 9}}
	if !sameEvidenceSet(left, right) {
		t.Fatal("same evidence pairs in a different order must be identical")
	}
	if sameEvidenceSet([]EvidenceSetItem{{LinkID: 1, EdgeID: 7}}, []EvidenceSetItem{{LinkID: 1, EdgeID: 8}}) {
		t.Fatal("changing an edge for the same link must change the evidence set")
	}
	if sameEvidenceSet([]EvidenceSetItem{{LinkID: 1, EdgeID: 7}}, []EvidenceSetItem{{LinkID: 1, EdgeID: 7}, {LinkID: 2, EdgeID: 9}}) {
		t.Fatal("adding a pair must change the evidence set")
	}
}

func TestEvidenceSetValidationRejectsBadRevisionScopeAndDuplicatePairs(t *testing.T) {
	cases := []struct {
		name string
		req  EvidenceSetProposal
	}{
		{name: "nonpositive revision", req: EvidenceSetProposal{Revision: 0}},
		{name: "nonpositive link", req: EvidenceSetProposal{Revision: 1, Items: []EvidenceSetItem{{LinkID: 0, EdgeID: 1}}}},
		{name: "nonpositive edge", req: EvidenceSetProposal{Revision: 1, Items: []EvidenceSetItem{{LinkID: 1, EdgeID: 0}}}},
		{name: "duplicate pair", req: EvidenceSetProposal{Revision: 1, Items: []EvidenceSetItem{{LinkID: 1, EdgeID: 2}, {LinkID: 1, EdgeID: 2}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := (Store{}).ProposeEvidenceSet(context.Background(), 1, 1, tc.req)
			if !errors.Is(err, platform.ErrInvalid) {
				t.Fatalf("ProposeEvidenceSet() error = %v, want ErrInvalid before database use", err)
			}
		})
	}
}

func TestReviewPreconditionsRejectInvalidStateAndEvidenceShapeBeforeDatabase(t *testing.T) {
	link := int64(4)
	cases := []Review{
		{Revision: 1, Status: "confirmed", LinkID: &link, Rationale: "   "},
		{Revision: 1, Status: "candidate", LinkID: &link, Rationale: "reason"},
		{Revision: 1, Status: "confirmed", Rationale: "reason"},
		{Revision: 1, Status: "insufficient", Rationale: ""},
	}
	for i, review := range cases {
		_, err := (Store{}).Review(context.Background(), 1, 1, review)
		if !errors.Is(err, platform.ErrInvalid) {
			t.Errorf("case %d: Review() error = %v, want ErrInvalid before database use", i, err)
		}
	}
}

func TestOutputRangeRequiresPairedOrderedNonnegativeBounds(t *testing.T) {
	zero, three, two, minusOne := int64(0), int64(3), int64(2), int64(-1)
	cases := []struct {
		name       string
		start, end *int64
		want       bool
	}{
		{name: "unspecified", want: true},
		{name: "valid half-open range", start: &zero, end: &three, want: true},
		{name: "empty range allowed", start: &two, end: &two, want: true},
		{name: "start only", start: &zero},
		{name: "end only", end: &three},
		{name: "reversed", start: &three, end: &two},
		{name: "negative", start: &minusOne, end: &zero},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validOutputRange(tc.start, tc.end); got != tc.want {
				t.Fatalf("validOutputRange() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExecutionRetestRejectsInvalidRequestBeforeDatabase(t *testing.T) {
	_, err := (Store{}).CreateExecutionRetest(context.Background(), 0, 0, ExecutionRetestRequest{})
	if !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("CreateExecutionRetest() error = %v, want ErrInvalid", err)
	}
}
