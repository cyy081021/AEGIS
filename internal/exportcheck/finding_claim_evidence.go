package exportcheck

import (
	"context"
	"database/sql"
	"log"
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
			var upper, lower, digit, hasSep bool
			for k := 0; k < len(token); k++ {
				switch c := token[k]; {
				case c >= 'A' && c <= 'Z':
					upper = true
				case c >= 'a' && c <= 'z':
					lower = true
				case c >= '0' && c <= '9':
					digit = true
				case c == '-' || c == '_':
					hasSep = true
				}
			}
			// Drop SCREAMING_SNAKE/hyphenated macros & standards (e.g. MAX_DRC_NAME_LEN-1,
			// CVE-2021-38199, CWE-125_OOB) and simple arithmetic subtractions (BufferSize-1)
			// while retaining generated resource IDs (mixed-case base62/base64url or pure hex).
			if !upper || !digit || (hasSep && !lower) || isArithmeticSubtraction(token) || seen[token] {
				continue
			}
			seen[token] = true
			out = append(out, token)
		}
	}
	return out
}

func isArithmeticSubtraction(token string) bool {
	idx := strings.LastIndexByte(token, '-')
	if idx <= 0 || idx >= len(token)-1 {
		return false
	}
	suffix := token[idx+1:]
	if len(suffix) > 3 {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		if suffix[i] < '0' || suffix[i] > '9' {
			return false
		}
	}
	prefix := token[:idx]
	for i := 0; i < len(prefix); i++ {
		if prefix[i] >= '0' && prefix[i] <= '9' {
			return false
		}
	}
	return true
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
	citedObs := 0
	for _, e := range evidence {
		if e.Kind != "observation" {
			continue
		}
		citedObs++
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
			log.Printf("research run %d: finding_claim_not_in_cited_evidence missing=%q cited_observations=%d", r.id, id, citedObs)
			return platform.Reason(platform.ErrInvalid, "finding_claim_not_in_cited_evidence")
		}
	}
	return nil
}
