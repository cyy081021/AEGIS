package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerAgentSessions(add routeAdder, m *agentruntime.Manager) {
	const root = "/v1/projects/{project}/agent-sessions"
	add("POST "+root, 202, func(r *http.Request) (any, error) {
		var input agentruntime.Request
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return idResponse(m.Start(r.Context(), pathID(r, "project"), input))
	})
	add("GET "+root+"/{session}", 200, func(r *http.Request) (any, error) {
		id := pathID(r, "session")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return m.Read(r.Context(), pathID(r, "project"), id)
	})
	add("POST "+root+"/{session}/cancel", 204, func(r *http.Request) (any, error) {
		id := pathID(r, "session")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		var input struct {
			Revision int64 `json:"revision"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return nil, m.Cancel(r.Context(), pathID(r, "project"), id, input.Revision)
	})
}
