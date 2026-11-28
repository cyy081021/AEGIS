package server

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func publishCoreDefinition(r *http.Request, core *workflow.Core, version bool) (any, error) {
	var raw json.RawMessage
	if err := decode(r, &raw); err != nil {
		return nil, err
	}
	var selector struct {
		ContractVersion int `json:"contract_version"`
	}
	if err := json.Unmarshal(raw, &selector); err != nil {
		return nil, platform.ErrInvalid
	}
	project := pathID(r, "project")
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	match := func(key string, expected int64) error {
		if !version {
			return nil
		}
		definition := pathID(r, "definition")
		if definition <= 0 || expected <= 0 {
			return platform.ErrInvalid
		}
		return definitionMatches(r.Context(), core.DB, project, definition, key)
	}
	if selector.ContractVersion == 4 {
		var req struct {
			workflow.TypedDefinition
			RequestKey string `json:"request_key"`
			Expected   *int64 `json:"expected_revision"`
		}
		if err := dec.Decode(&req); err != nil || version != (req.Expected != nil) {
			return nil, platform.ErrInvalid
		}
		var expected int64
		if req.Expected != nil {
			expected = *req.Expected
		}
		if err := match(req.Key, expected); err != nil {
			return nil, err
		}
		return core.PublishTyped(r.Context(), project, req.TypedDefinition, req.RequestKey, expected)
	}
	if !version {
		var req workflow.DefinitionRequest
		if err := dec.Decode(&req); err != nil {
			return nil, platform.ErrInvalid
		}
		return core.Publish(r.Context(), project, req, 0)
	}
	var req struct {
		workflow.DefinitionRequest
		Expected int64 `json:"expected_revision"`
	}
	if err := dec.Decode(&req); err != nil {
		return nil, platform.ErrInvalid
	}
	if err := match(req.Key, req.Expected); err != nil {
		return nil, err
	}
	return core.Publish(r.Context(), project, req.DefinitionRequest, req.Expected)
}

func registerTypedWorkflowInvocations(add routeAdder, store coreb.Store) {
	add("GET /v1/projects/{project}/workflow-runs/{run}/fixed-inputs", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		return store.ReadWorkflowFixedInputs(r.Context(), pathID(r, "project"), pathID(r, "run"))
	})
	const base = "/v1/projects/{project}/workflow-runs/{run}/steps/{step}/invocation"
	add("GET "+base, 200, func(r *http.Request) (any, error) {
		return store.ReadWorkflowStep(r.Context(), pathID(r, "project"), pathID(r, "run"), r.PathValue("step"))
	})
	add("POST "+base, 201, func(r *http.Request) (any, error) {
		var req struct {
			coreb.CreateRequest
			RunRevision  int64 `json:"expected_run_revision"`
			StepRevision int64 `json:"expected_step_revision"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		link := workflow.TypedAnalysis{RunID: pathID(r, "run"), StepKey: r.PathValue("step"), RunRevision: req.RunRevision, StepRevision: req.StepRevision}
		return store.CreateWorkflowStep(r.Context(), pathID(r, "project"), link, req.CreateRequest)
	})
}
