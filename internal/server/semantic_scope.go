package server

import (
	"strings"
	"unicode"
)

type queryScope struct {
	Version  int      `json:"version"`
	Mode     string   `json:"mode"`
	Editions []string `json:"editions,omitempty"`
}

func (q queryScope) valid() bool {
	if q.Version != 1 || len(q.Editions) > 8 {
		return false
	}
	switch q.Mode {
	case "current", "historical", "all":
		return len(q.Editions) == 0
	case "edition":
		if len(q.Editions) != 1 {
			return false
		}
	case "compare":
		if len(q.Editions) < 2 {
			return false
		}
	default:
		return false
	}
	for i, edition := range q.Editions {
		if !label(edition, 64) || strings.TrimSpace(edition) != edition {
			return false
		}
		for _, prev := range q.Editions[:i] {
			if strings.EqualFold(edition, prev) {
				return false
			}
		}
	}
	return true
}

func (in searchInput) exclude(it semanticItem) string {
	if in.Scope != nil {
		switch in.Scope.Mode {
		case "all":
			return ""
		case "current", "historical":
			if it.Current == (in.Scope.Mode == "current") {
				return ""
			}
			return "edition_scope"
		default:
			for _, edition := range in.Scope.Editions {
				if strings.EqualFold(edition, it.Edition) {
					return ""
				}
			}
			return "edition_mismatch"
		}
	}
	switch {
	case in.Edition != "" && !strings.EqualFold(it.Edition, in.Edition):
		return "edition_mismatch"
	case in.Edition == "" && it.Current == in.Historical:
		return "edition_scope"
	}
	return ""
}

// Facets are caller-declared literal passage requirements. They are a
// reproducible support signal. Interpretation and factual review remain downstream.
func normalizePassage(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	return strings.Join(words, " ")
}

func supportMatches(text string, facets [][]string) []int {
	var matches []int
	body := " " + normalizePassage(text) + " "
	for i, alternatives := range facets {
		for _, term := range alternatives {
			phrase := normalizePassage(term)
			hasHan := strings.ContainsFunc(phrase, func(r rune) bool { return unicode.Is(unicode.Han, r) })
			if strings.Contains(body, " "+phrase+" ") || (hasHan && strings.Contains(body, phrase)) {
				matches = append(matches, i+1)
				break
			}
		}
	}
	return matches
}

func validFacets(facets [][]string) bool {
	if len(facets) == 0 || len(facets) > 8 {
		return false
	}
	for _, group := range facets {
		if len(group) == 0 || len(group) > 8 {
			return false
		}
		for _, term := range group {
			if !label(term, 120) || normalizePassage(term) == "" {
				return false
			}
		}
	}
	return true
}

type passageCoverage struct {
	Edition       string `json:"edition,omitempty"`
	MissingFacets []int  `json:"missing_facets"`
}

func recordCoverage(out *searchReceipt, in searchInput) {
	if in.Strategy != "evidence-v1" {
		return
	}
	editions := in.Scope.Editions
	if len(editions) == 0 {
		editions = []string{""}
	}
	out.Support = "covered"
	out.Coverage = make([]passageCoverage, 0, len(editions))
	for _, edition := range editions {
		seen := map[int]bool{}
		for _, item := range out.Items {
			if item.Selected && (edition == "" || strings.EqualFold(item.Edition, edition)) {
				for _, ordinal := range item.Facets {
					seen[ordinal] = true
				}
			}
		}
		part := passageCoverage{Edition: edition, MissingFacets: []int{}}
		for i := range in.Facets {
			if !seen[i+1] {
				out.Support = "incomplete"
				part.MissingFacets = append(part.MissingFacets, i+1)
			}
		}
		out.Coverage = append(out.Coverage, part)
	}
}
