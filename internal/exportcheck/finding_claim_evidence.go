package exportcheck

import (
	"context"
	"database/sql"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// claimIdentifiers returns the generated resource identifiers a finding says its
// defect is about: a run of 12 to 24 url-safe characters that carries both an
// upper-case letter and a digit. That shape keeps every identifier these targets
// generate while leaving ordinary words, header names, field names and tenant
// labels out, so a legitimate finding is not refused for naming them.
func claimIdentifiers(texts ...string) []string {
	const minLen, maxLen = 12, 24
	isToken := func(r byte) bool {
		return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_'
	}
	seen := map[string]bool{}
	var out []string
	for _, text := range texts {
		for i := 0; i < len(text); {
			if !isToken(text[i]) {
				i++
				continue
			}
			j := i
			for j < len(text) && isToken(text[j]) {
				j++
			}
			token := text[i:j]
			i = j
			if len(token) < minLen || len(token) > maxLen {
				continue
			}
			var upper, digit bool
			for k := 0; k < len(token); k++ {
				switch c := token[k]; {
				case c >= 'A' && c <= 'Z':
					upper = true
				case c >= '0' && c <= '9':
					digit = true
				}
			}
			if !upper || !digit || seen[token] {
				continue
			}
			seen[token] = true
			out = append(out, token)
		}
	}
	return out
}

// verifyClaimInCitedEvidence refuses a finding whose stated object appears in no
// observation it saved. docs-rules-003 claimed a reviewer document leaked to a
// guest while citing only an editor document's observation, where the isolation
// held; the observation that actually showed the leak was never saved. Requiring
// the named object to appear in the saved observations is what makes "one
// object's correct behaviour cannot vouch for another object's defect" hold
// without any semantic judgement about the claim itself.
func (s *Service) verifyClaimInCitedEvidence(ctx context.Context, tx *sql.Tx, r run, a FindingAssessment, evidence []FindingEvidence) error {
	ids := claimIdentifiers(a.Impact, strings.Join(a.Conditions, " "), strings.Join(a.Reproduction, " "))
	if len(ids) == 0 {
		return nil
	}
	var bodies strings.Builder
	for _, e := range evidence {
		if e.Kind != "observation" {
			continue
		}
		for _, action := range r.Actions {
			o := action.Observation
			if o == nil || o.ObservationID != e.ID {
				continue
			}
			body := httpBoundedBuffer{limit: 32768}
			meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, r.project, o.ArtifactID, o.ArtifactVersion, &body)
			if err != nil {
				return err
			}
			if meta.SHA256 != o.SHA256 {
				return platform.Reason(platform.ErrConflict, "finding_evidence_changed")
			}
			bodies.WriteString(body.String())
		}
	}
	saved := bodies.String()
	for _, id := range ids {
		if !strings.Contains(saved, id) {
			return platform.Reason(platform.ErrInvalid, "finding_claim_not_in_cited_evidence")
		}
	}
	return nil
}
