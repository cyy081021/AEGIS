package server

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/bootstrap"
	"github.com/cyy081021/AEGIS/internal/exportcheck"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Deployment contains public switches captured after startup validation. It carries no credentials or locations.
type Deployment struct {
	AutomaticJobs    bool
	LocalModel       bool
	LocalVerifier    bool
	CloudProviders   []agentruntime.ProviderStatus
	ExportChecks     *exportcheck.Service
	SkillTrustAdmins []string
}

func noQuery(r *http.Request) error {
	if r.URL.RawQuery != "" {
		return platform.ErrInvalid
	}
	return nil
}

//go:embed contracts/session-input.v1.json
var archiveInputSchema json.RawMessage

//go:embed contracts/draft.v1.json
var archiveDraftSchema json.RawMessage

//go:embed contracts/session-report.v1.json
var archiveReportSchema json.RawMessage

//go:embed contracts/preview-input.v1.json
var previewInputSchema json.RawMessage

//go:embed contracts/preview-output.v1.json
var previewOutputSchema json.RawMessage

type catalogState struct {
	Implementation string `json:"implementation"`
	Verification   string `json:"verification"`
	Mode           string `json:"mode"`
	Availability   string `json:"availability"`
}

type feature struct {
	ID  int64  `json:"id"`
	Key string `json:"key"`
	catalogState
}

func features(d Deployment) []feature {
	switchState := func(on bool) string {
		if on {
			return "configured"
		}
		return "disabled"
	}
	return []feature{
		{1, "project-archives", catalogState{"implemented", "verified", "read_only", "available"}},
		{2, "work-unit-auto-dispatch", catalogState{"implemented", "verified", "mock", switchState(d.AutomaticJobs)}},
		{3, "archive-session", catalogState{"implemented", "verified", "local", "available"}},
		{4, "deterministic-model", catalogState{"implemented", "verified", "mock", "available"}},
		{5, "local-model", catalogState{"implemented", "verified", "local", switchState(d.LocalModel)}},
		{6, "local-file-verifier", catalogState{"implemented", "verified", "local", switchState(d.LocalVerifier)}},
		{7, "session-report", catalogState{"implemented", "verified", "read_only", "available"}},
		{8, "domain-workflow-presets", catalogState{"preview", "unverified", "descriptor_only", "unavailable"}},
		{9, "general-agent-loop", catalogState{"unavailable", "unverified", "none", "unavailable"}},
		{10, "multi-step-workflow", catalogState{"unavailable", "unverified", "none", "unavailable"}},
		{11, "workflow-catalog", catalogState{"implemented", "verified", "read_only", "available"}},
		{12, "document-workflow", catalogState{"implemented", "unverified", "local", switchState(d.AutomaticJobs)}},
		{13, "context-snapshots", catalogState{"implemented", "unverified", "local", "available"}},
	}
}

type profileSelection struct {
	Profile string `json:"profile"`
	Version int    `json:"version"`
}

type workflowDescriptor struct {
	ID      int64  `json:"id"`
	Key     string `json:"key"`
	Version int    `json:"version"`
	Domain  string `json:"domain"`
	Title   string `json:"title"`
	catalogState
	Profile      *profileSelection `json:"profile"`
	InputSchema  json.RawMessage   `json:"input_schema"`
	OutputSchema json.RawMessage   `json:"output_schema"`
}

func workflows() []workflowDescriptor {
	// Identifiers are stable across editions; the version identifies the descriptor and schemas.
	definitions := []struct {
		id                 int64
		key, domain, title string
		preview            bool
	}{
		{1, "material-analysis", "general-archives", "材料分析", false},
		{2, "document-review", "general-archives", "文档审阅", false},
		{3, "evidence-review", "evidence-governance", "证据复核草稿", false},
		{4, "report", "general-archives", "报告草稿", false},
		{5, "domain-review-layout", "domain-archives", "领域资料复核（展示预留）", true},
		{6, "component-inventory-layout", "software-documentation", "软件组件档案（展示预留）", true},
	}
	out := make([]workflowDescriptor, 0, len(definitions))
	for _, def := range definitions {
		w := workflowDescriptor{ID: def.id, Key: def.key, Version: 1, Domain: def.domain, Title: def.title}
		if def.preview {
			w.catalogState = catalogState{"preview", "unverified", "descriptor_only", "unavailable"}
			w.InputSchema, w.OutputSchema = previewInputSchema, previewOutputSchema
		} else {
			w.catalogState = catalogState{"implemented", "verified", "mock", "available"}
			w.Profile = &profileSelection{def.key, 1}
			w.InputSchema, w.OutputSchema = archiveInputSchema, archiveDraftSchema
		}
		out = append(out, w)
	}
	return out
}

func catalogPage[T any](r *http.Request, rows []T, domainFilter bool, fields func(T) (int64, catalogState, string)) (listResponse[T], error) {
	allowed := []string{"implementation", "verification", "mode", "availability"}
	if domainFilter {
		allowed = append(allowed, "domain")
	}
	page, err := parseListPage(r, allowed...)
	if err != nil {
		return listResponse[T]{}, err
	}
	enums := map[string][]string{
		"implementation": {"implemented", "preview", "unavailable"},
		"verification":   {"verified", "unverified", "deferred"},
		"mode":           {"local", "mock", "read_only", "descriptor_only", "none"},
		"availability":   {"available", "unavailable", "disabled", "configured"},
		"domain":         {"general-archives", "evidence-governance", "domain-archives", "software-documentation"},
	}
	for key, value := range page.Filters {
		if !slices.Contains(enums[key], value) {
			return listResponse[T]{}, platform.ErrInvalid
		}
	}
	selected := make([]T, 0, len(rows))
	for _, row := range rows {
		_, state, domain := fields(row)
		values := map[string]string{"implementation": state.Implementation, "verification": state.Verification, "mode": state.Mode, "availability": state.Availability, "domain": domain}
		match := true
		for key, want := range page.Filters {
			if values[key] != want {
				match = false
				break
			}
		}
		if match {
			selected = append(selected, row)
		}
	}
	return memoryListPage(selected, page, func(row T) int64 {
		id, _, _ := fields(row)
		return id
	}), nil
}

func registerDiscovery(add routeAdder, db *sql.DB, deployment Deployment) {
	add("GET /v1/identity", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		return map[string]string{"actor": platform.Actor(r.Context())}, nil
	})
	add("GET /v1/system/status", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		var version, count int
		err := db.QueryRowContext(r.Context(), "SELECT count(*),coalesce(max(version),0) FROM aegis_version").Scan(&count, &version)
		if err != nil || count != 1 || version != bootstrap.CurrentVersion() {
			return nil, errSystemUnavailable
		}
		return map[string]any{"api_version": platform.APIVersion, "service_version": platform.Version, "schema_version": version,
			"database": "ready", "deployment": "single_host", "v040_endurance": "deferred"}, nil
	})
	add("GET /v1/feature-status", 200, func(r *http.Request) (any, error) {
		return catalogPage(r, features(deployment), false, func(f feature) (int64, catalogState, string) { return f.ID, f.catalogState, "" })
	})
	add("GET /v1/workflow-catalog", 200, func(r *http.Request) (any, error) {
		return catalogPage(r, workflows(), true, func(w workflowDescriptor) (int64, catalogState, string) { return w.ID, w.catalogState, w.Domain })
	})
	add("GET /v1/workflow-catalog/{descriptor}/versions/{edition}", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		id, version := pathID(r, "descriptor"), pathID(r, "edition")
		if id < 1 || version < 1 {
			return nil, platform.ErrInvalid
		}
		for _, w := range workflows() {
			if w.ID == id && int64(w.Version) == version {
				return w, nil
			}
		}
		return nil, sql.ErrNoRows
	})
	add("GET /v1/report-schemas/archive-session/versions/1", 200, func(r *http.Request) (any, error) {
		if err := noQuery(r); err != nil {
			return nil, err
		}
		return archiveReportSchema, nil
	})
}
