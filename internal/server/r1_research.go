package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/research"
)

// registerR1Research exposes additive project-scoped operations for attaching
// existing observations to exact execution output members.
func registerR1Research(add routeAdder, store research.Store) {
	const root = "/v1/projects/{project}/research-executions/{execution}/output-evidence"
	add("POST "+root, 201, func(r *http.Request) (any, error) {
		var v struct {
			OutputRole         string `json:"output_role"`
			OutputOrdinal      int    `json:"output_ordinal"`
			EvidenceID         int64  `json:"evidence_id"`
			ObservationID      int64  `json:"observation_id"`
			ObservationVersion int64  `json:"observation_version"`
			LinkID             int64  `json:"link_id"`
			ByteStart          *int64 `json:"byte_start"`
			ByteEnd            *int64 `json:"byte_end"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(store.BindOutputEvidence(r.Context(), pathID(r, "project"), pathID(r, "execution"), v.OutputRole, v.OutputOrdinal, v.EvidenceID, v.ObservationID, v.ObservationVersion, v.LinkID, v.ByteStart, v.ByteEnd))
	})
	add("GET "+root, 200, func(r *http.Request) (any, error) {
		after, limit, err := pageArgs(r)
		if err != nil {
			return nil, err
		}
		return store.OutputEvidenceList(r.Context(), pathID(r, "project"), pathID(r, "execution"), after, limit)
	})
	const retests = "/v1/projects/{project}/research/findings/{finding}/retests"
	add("POST "+retests, 201, func(r *http.Request) (any, error) {
		var v research.ExecutionRetestRequest
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(store.CreateExecutionRetest(r.Context(), pathID(r, "project"), pathID(r, "finding"), v))
	})
	add("GET "+retests, 200, func(r *http.Request) (any, error) {
		after, limit, err := pageArgs(r)
		if err != nil {
			return nil, err
		}
		return store.ListExecutionRetests(r.Context(), pathID(r, "project"), pathID(r, "finding"), after, limit)
	})
}
