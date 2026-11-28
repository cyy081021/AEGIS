package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/exportcheck"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func registerExportChecks(add routeAdder, s *exportcheck.Service) {
	const root = "/v1/projects/{project}/export-checks"
	add("POST "+root, http.StatusAccepted, func(r *http.Request) (any, error) {
		var plan exportcheck.Plan
		if err := decode(r, &plan); err != nil {
			return nil, err
		}
		return s.Start(r.Context(), pathID(r, "project"), plan)
	})
	add("GET "+root+"/{check}", http.StatusOK, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		id := pathID(r, "check")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return s.Read(r.Context(), pathID(r, "project"), id)
	})
	add("POST "+root+"/{check}/cancel", http.StatusNoContent, func(r *http.Request) (any, error) {
		id := pathID(r, "check")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		var q struct {
			Revision int64 `json:"revision"`
		}
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		return nil, s.Cancel(r.Context(), pathID(r, "project"), id, q.Revision)
	})
}
