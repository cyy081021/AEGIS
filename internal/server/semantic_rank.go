package server

import (
	"math"
	"sort"
)

type searchInput struct {
	Strategy   string      `json:"strategy,omitempty"`
	Query      string      `json:"query"`
	Edition    string      `json:"edition,omitempty"`
	Historical bool        `json:"historical,omitempty"`
	Budget     int         `json:"budget,omitempty"`
	Scope      *queryScope `json:"scope,omitempty"`
	Facets     [][]string  `json:"support_facets,omitempty"`
}
type semanticItem struct {
	vector    []float32
	Peer      int64   `json:"supporting_material_id,omitempty"`
	PeerScore float64 `json:"passage_similarity,omitempty"`
	Material  int64   `json:"material_id"`
	Name      string  `json:"name"`
	Family    string  `json:"family"`
	Edition   string  `json:"edition"`
	Language  string  `json:"language"`
	Current   bool    `json:"current"`
	SHA       string  `json:"sha256"`
	Semantic  float64 `json:"semantic"`
	Lexical   float64 `json:"lexical"`
	Score     float64 `json:"score"`
	Start     int     `json:"range_start"`
	End       int     `json:"range_end"`
	Selected  bool    `json:"selected"`
	Reason    string  `json:"reason"`
	Rank      int     `json:"candidate_rank,omitempty"`
	Facets    []int   `json:"matched_facets,omitempty"`
	Content   string  `json:"content,omitempty"`
}

func channelScore(query, windows []vectorWindow) (float64, int, int) {
	best := -2.0
	var start, end int
	for _, w := range windows {
		for _, q := range query {
			var sum float64
			for i, v := range w.V {
				sum += float64(v) * float64(q.V[i])
			}
			if sum > best {
				best, start, end = sum, w.Start, w.End
			}
		}
	}
	return best, start, end
}
func applyRank(items []semanticItem, in searchInput) []semanticItem {
	// Preserve semantic-only candidates. Lexical evidence adds a bounded tie-breaking bonus.
	// Compare edition applicability before selecting either channel's candidate pool.
	eligible := make([]semanticItem, 0, len(items))
	rejected := make([]semanticItem, 0)
	for _, it := range items {
		it.Score = it.Semantic + 0.04*it.Lexical
		if reason := in.exclude(it); reason != "" {
			it.Reason = reason
			rejected = append(rejected, it)
		} else {
			eligible = append(eligible, it)
		}
	}
	stable := func(a, b semanticItem) bool {
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.Material < b.Material
	}
	sort.Slice(rejected, func(i, j int) bool { return stable(rejected[i], rejected[j]) })
	// Independent top-k candidate generation for each channel; one cannot veto the other.
	ids := map[int64]bool{}
	for _, lex := range []bool{false, true} {
		sort.Slice(eligible, func(i, j int) bool {
			a, b := eligible[i], eligible[j]
			if lex && a.Lexical != b.Lexical {
				return a.Lexical > b.Lexical
			}
			if a.Semantic != b.Semantic {
				return a.Semantic > b.Semantic
			}
			return a.Material < b.Material
		})
		for i, it := range eligible {
			if i >= 20 {
				break
			}
			if !lex || it.Lexical > 0 {
				ids[it.Material] = true
			}
		}
	}
	pool := make([]semanticItem, 0, len(ids))
	var top float64
	for _, it := range eligible {
		if ids[it.Material] {
			pool = append(pool, it)
			top = math.Max(top, it.Semantic)
		}
	}
	sort.Slice(pool, func(i, j int) bool { return stable(pool[i], pool[j]) })
	// Abstention and coverage are separate from candidate membership.
	for i := range pool {
		it := &pool[i]
		if in.Scope != nil {
			it.Rank = i + 1
		}
		switch {
		case in.Strategy == "evidence-v1":
			it.Reason = "eligible" // evaluated against the actual passage before preparing a receipt
		case in.Strategy != "g8-no-query-gate" && top < 0.66:
			it.Reason = "insufficient_relevance"
		case it.Semantic < math.Max(0.53, top-0.16):
			it.Reason = "weak_support"
		default:
			it.Reason = "eligible"
		}
	}
	if len(rejected) > 5 {
		rejected = rejected[:5]
	}
	if in.Strategy == "g8" || in.Strategy == "g8-no-query-gate" {
		includeParallelPassages(pool)
	}
	return append(pool, rejected...)
}

// Only a mutually closest passage in a different language can supply supporting
// context. Candidate generation and the query-level abstention gate stay intact.
func includeParallelPassages(pool []semanticItem) {
	nearest := make([]int, len(pool))
	sim := make([]float64, len(pool))
	tied := make([]bool, len(pool))
	for i := range nearest {
		nearest[i] = -1
	}
	for i, a := range pool {
		for j := i + 1; j < len(pool); j++ {
			b := pool[j]
			if a.Family != b.Family || a.Edition != b.Edition || a.Language == b.Language || len(a.vector) != 384 || len(b.vector) != 384 {
				continue
			}
			var similarity float64
			for k, v := range a.vector {
				similarity += float64(v) * float64(b.vector[k])
			}
			for _, pair := range [][2]int{{i, j}, {j, i}} {
				k, other := pair[0], pair[1]
				if similarity > sim[k]+1e-7 {
					nearest[k], sim[k], tied[k] = other, similarity, false
				} else if math.Abs(similarity-sim[k]) < 1e-7 {
					tied[k] = true
				}
			}
		}
	}
	for i := range pool {
		j := nearest[i]
		if j < 0 || nearest[j] != i || tied[i] || tied[j] || sim[i] < 0.70 {
			continue
		}
		if pool[i].Reason == "weak_support" && pool[i].Semantic >= 0.48 && pool[j].Reason == "eligible" {
			pool[i].Reason = "eligible"
			pool[i].Peer = pool[j].Material
			pool[i].PeerScore = sim[i]
		}
	}
}
