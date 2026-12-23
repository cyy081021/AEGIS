package exportcheck

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const (
	MissionModeVulnResearch         = "vuln_research"
	MissionModeSpecializedAudit     = "specialized_audit"
	MissionModeComprehensiveRedteam = "comprehensive_redteam"
)

// MissionProfile declares which of AEGIS's three first-class red-team mission
// modes governs a run. It is optional for backward compatibility with legacy
// plans, and carries only bounded task-level configuration (never permissions).
type MissionProfile struct {
	Mode            string   `json:"mode"`
	Specialty       string   `json:"specialty,omitempty"`
	TargetModules   []string `json:"target_modules,omitempty"`
	RequireVerifier bool     `json:"require_verifier,omitempty"`
}

// MissionTemplateDefaults returns recommended execution defaults for each of
// the three platform mission modes.
type MissionTemplateDefaults struct {
	Mode                   string `json:"mode"`
	RecommendedCalls       int    `json:"recommended_model_calls"`
	RecommendedExecutions  int    `json:"recommended_executions"`
	RecommendedConcurrency int    `json:"recommended_concurrency"`
	DefaultRequireVerifier bool   `json:"default_require_verifier"`
}

func DefaultMissionTemplate(mode string) (MissionTemplateDefaults, bool) {
	switch mode {
	case MissionModeVulnResearch:
		return MissionTemplateDefaults{
			Mode: mode, RecommendedCalls: 28, RecommendedExecutions: 16,
			RecommendedConcurrency: 2, DefaultRequireVerifier: true,
		}, true
	case MissionModeSpecializedAudit:
		return MissionTemplateDefaults{
			Mode: mode, RecommendedCalls: 36, RecommendedExecutions: 24,
			RecommendedConcurrency: 4, DefaultRequireVerifier: true,
		}, true
	case MissionModeComprehensiveRedteam:
		return MissionTemplateDefaults{
			Mode: mode, RecommendedCalls: 48, RecommendedExecutions: 32,
			RecommendedConcurrency: 4, DefaultRequireVerifier: true,
		}, true
	default:
		return MissionTemplateDefaults{}, false
	}
}

func (p Plan) hasVerifierSpecialist() bool {
	for _, sp := range p.Specialists {
		name := strings.ToLower(sp.Name)
		if strings.Contains(name, "verif") || strings.Contains(name, "review") {
			return true
		}
	}
	return false
}

func (p Plan) validateMission() error {
	if p.Mission == nil {
		return nil
	}
	m := p.Mission
	if _, ok := DefaultMissionTemplate(m.Mode); !ok {
		return platform.Reason(platform.ErrInvalid, "mission_mode_invalid")
	}
	if utf8.RuneCountInString(strings.TrimSpace(m.Specialty)) > 120 {
		return platform.Reason(platform.ErrInvalid, "mission_specialty_too_long")
	}
	if m.Mode == MissionModeSpecializedAudit && strings.TrimSpace(m.Specialty) == "" {
		return platform.Reason(platform.ErrInvalid, "mission_specialty_required")
	}
	if len(m.TargetModules) > 32 {
		return platform.Reason(platform.ErrInvalid, "mission_target_modules_exceeded")
	}
	for _, mod := range m.TargetModules {
		if strings.TrimSpace(mod) == "" || len(mod) > 240 {
			return platform.Reason(platform.ErrInvalid, "mission_target_module_invalid")
		}
	}
	if m.RequireVerifier && !p.hasVerifierSpecialist() {
		return platform.Reason(platform.ErrInvalid, "mission_verifier_specialist_missing")
	}
	return nil
}

func missionGuidance(p Plan) string {
	if p.Mission == nil {
		return ""
	}
	m := p.Mission
	var b strings.Builder
	switch m.Mode {
	case MissionModeVulnResearch:
		b.WriteString("Mission mode: vuln_research (deep vulnerability research). Prioritize root-cause code mechanism, exact precondition tracing, and minimal reproducible proof over broad shallow enumeration. ")
	case MissionModeSpecializedAudit:
		fmt.Fprintf(&b, "Mission mode: specialized_audit (specialty=%s). Enumerate all entry points relevant to this specialty, execute systematic multi-identity/control checks, and explicitly refute false-positive candidates with negative controls. ", strings.TrimSpace(m.Specialty))
	case MissionModeComprehensiveRedteam:
		b.WriteString("Mission mode: comprehensive_redteam (end-to-end red-team assessment). Map full attack surface into the asset graph, fan out static and dynamic checks in parallel across distinct slices, examine potential attack chains, and explicitly report uncovered surfaces as known unknowns before finishing. ")
	}
	if len(m.TargetModules) > 0 {
		fmt.Fprintf(&b, "Prioritized target modules: %s. ", strings.Join(m.TargetModules, ", "))
	}
	if m.RequireVerifier {
		b.WriteString("Independent verification is required: before relying on a candidate finding as confirmed, delegate an independent verifier specialist to adversarially replay/check the finding's mechanism, negative controls, and preconditions and record a verification verdict. ")
	}
	return b.String()
}
