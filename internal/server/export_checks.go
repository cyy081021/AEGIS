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
		// The exporter route accepts the historic fixed profile or a run that
		// declares its own tool set, and nothing else.
		if plan.Counter != nil || len(plan.Tools) > 0 {
			return nil, platform.ErrInvalid
		}
		return s.Start(r.Context(), pathID(r, "project"), plan)
	})
	const researchRoot = "/v1/projects/{project}/research-checks"
	add("GET "+researchRoot, http.StatusOK, func(r *http.Request) (any, error) {
		page, err := parseListPage(r)
		if err != nil {
			return nil, err
		}
		var after *int64
		if page.HasAfter {
			after = &page.After
		}
		return s.List(r.Context(), pathID(r, "project"), after, page.Limit, page.Desc)
	})
	add("GET "+researchRoot+"/{check}/review-brief", http.StatusOK, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		id := pathID(r, "check")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return s.ReadReviewBrief(r.Context(), pathID(r, "project"), id)
	})
	add("GET "+researchRoot+"/{check}/blackboard", http.StatusOK, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		id := pathID(r, "check")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return s.ReadBlackboard(r.Context(), pathID(r, "project"), id)
	})
	add("GET "+researchRoot+"/{check}/redteam-report", http.StatusOK, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		id := pathID(r, "check")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return s.ReadRedTeamReport(r.Context(), pathID(r, "project"), id)
	})
	add("POST "+researchRoot, http.StatusAccepted, func(r *http.Request) (any, error) {
		var plan exportcheck.Plan
		if err := decode(r, &plan); err != nil {
			return nil, err
		}
		// This route carries the bounded research profiles: the historic counter
		// profile or a run that declares its own tool set.
		if plan.Counter == nil && len(plan.Tools) == 0 {
			return nil, platform.ErrInvalid
		}
		return s.Start(r.Context(), pathID(r, "project"), plan)
	})
	read := func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		id := pathID(r, "check")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return s.Read(r.Context(), pathID(r, "project"), id)
	}
	add("GET "+root+"/{check}", http.StatusOK, read)
	add("GET "+researchRoot+"/{check}", http.StatusOK, read)
	cancel := func(r *http.Request) (any, error) {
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
	}
	add("POST "+root+"/{check}/cancel", http.StatusNoContent, cancel)
	add("POST "+researchRoot+"/{check}/cancel", http.StatusNoContent, cancel)
}
