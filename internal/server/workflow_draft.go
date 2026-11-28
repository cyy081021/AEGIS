package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerWorkflowDrafts(add routeAdder, store coreb.Store) {
	const base = "/v1/projects/{project}/workflow-runs/{run}/invocation"
	add("GET "+base, 200, func(r *http.Request) (any, error) {
		return store.ReadWorkflowDraft(r.Context(), pathID(r, "project"), pathID(r, "run"))
	})
	add("POST "+base, 201, func(r *http.Request) (any, error) {
		var body struct {
			coreb.CreateRequest
			ExpectedRevision int64              `json:"expected_revision"`
			EvidenceID       platform.DecimalID `json:"evidence_id"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		link := coreb.WorkflowDraft{RunID: pathID(r, "run"), Revision: body.ExpectedRevision, EvidenceID: int64(body.EvidenceID)}
		return store.CreateWorkflowDraft(r.Context(), pathID(r, "project"), link, body.CreateRequest)
	})
}
