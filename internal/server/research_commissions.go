package server

import (
	"net/http"

	"github.com/cyy081021/AEGIS/internal/exportcheck"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// registerResearchCommissions exposes the product entry into a research run.
// The presets and materials routes are read-only and report what the project
// can currently accept and which exact inputs may be selected; the budget
// route reports configured, enforced, metered and unavailable cost state; the
// create route resolves and pins the fixed records server-side and then starts
// the same run the raw research-checks route starts.
func registerResearchCommissions(add routeAdder, s *exportcheck.Service) {
	const root = "/v1/projects/{project}/research-commissions"
	add("GET "+root+"/presets", http.StatusOK, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		return s.CommissionPresets(r.Context(), pathID(r, "project"))
	})
	add("GET "+root+"/materials", http.StatusOK, func(r *http.Request) (any, error) {
		page, err := parseListPage(r, "q")
		if err != nil {
			return nil, err
		}
		return s.CommissionMaterials(r.Context(), pathID(r, "project"), page.After, page.Limit, page.Filters["q"])
	})
	add("GET "+root+"/materials/{material}/artifacts/{artifact}/versions/{version}", http.StatusOK, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		return s.CheckCommissionAttachment(r.Context(), pathID(r, "project"), pathID(r, "material"), pathID(r, "artifact"), pathID(r, "version"))
	})
	add("GET "+root+"/{run}/budget", http.StatusOK, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		id := pathID(r, "run")
		if id <= 0 {
			return nil, platform.ErrInvalid
		}
		return s.CommissionBudget(r.Context(), pathID(r, "project"), id)
	})
	add("POST "+root, http.StatusAccepted, func(r *http.Request) (any, error) {
		var req exportcheck.CommissionRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return s.StartCommission(r.Context(), pathID(r, "project"), req)
	})
}
