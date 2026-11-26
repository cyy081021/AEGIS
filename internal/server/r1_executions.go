package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerR1Executions(add routeAdder, m *execution.Manager) {
	const p = "/v1/projects/{project}"
	add("POST "+p+"/research-executions", 202, func(r *http.Request) (any, error) {
		var q execution.FixtureRequest
		if e := decode(r, &q); e != nil {
			return nil, e
		}
		return idResponse(m.StartFixture(r.Context(), pathID(r, "project"), q))
	})
	add("GET "+p+"/research-executions/{execution}", 200, func(r *http.Request) (any, error) {
		return m.ReadFixture(r.Context(), pathID(r, "project"), pathID(r, "execution"))
	})
	add("PUT "+p+"/research-tool-grants", 204, func(r *http.Request) (any, error) {
		var q struct {
			Actor   string `json:"actor"`
			Tool    string `json:"tool"`
			Enabled *bool  `json:"enabled"`
		}
		if e := decode(r, &q); e != nil {
			return nil, e
		}
		if !actorPattern.MatchString(q.Actor) || q.Enabled == nil {
			return nil, platform.ErrInvalid
		}
		return nil, m.GrantFixture(r.Context(), pathID(r, "project"), q.Actor, q.Tool, *q.Enabled)
	})
}
