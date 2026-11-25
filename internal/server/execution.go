package server

import (
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"net/http"
)

func registerExecutions(add routeAdder, m *execution.Manager) {
	const root = "/v1/projects/{project}"
	add("GET "+root+"/execution-environment", 200, func(r *http.Request) (any, error) { return m.Read(r.Context(), pathID(r, "project"), 0, true) })
	add("PUT "+root+"/execution-grants", 204, func(r *http.Request) (any, error) {
		var v struct {
			Actor   string `json:"actor"`
			Enabled *bool  `json:"enabled"`
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		if !actorPattern.MatchString(v.Actor) || v.Enabled == nil {
			return nil, platform.ErrInvalid
		}
		return nil, m.Grant(r.Context(), pathID(r, "project"), v.Actor, *v.Enabled)
	})
	add("POST "+root+"/executions", 202, func(r *http.Request) (any, error) {
		var v execution.Request
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return idResponse(m.Start(r.Context(), pathID(r, "project"), v))
	})
	add("GET "+root+"/executions/{execution}", 200, func(r *http.Request) (any, error) {
		return m.Read(r.Context(), pathID(r, "project"), pathID(r, "execution"), false)
	})
	add("POST "+root+"/executions/{execution}/cancel", 204, func(r *http.Request) (any, error) {
		if r.ContentLength != 0 {
			return nil, platform.ErrInvalid
		}
		return nil, m.Cancel(r.Context(), pathID(r, "project"), pathID(r, "execution"))
	})
}
