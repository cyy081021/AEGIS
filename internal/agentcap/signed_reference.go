package agentcap

import "encoding/json"

// SkillReferenceModelUseKey authorizes a declared data consumer. It has no MCP
// mapping or callable tool implementation.
const SkillReferenceModelUseKey = "skill.reference.model-use@1"

func signedReferencePolicy() Capability {
	return Capability{
		Key:            SkillReferenceModelUseKey,
		Version:        1,
		Description:    "Authorize explicitly pinned signed reference data for the bounded local document analysis contract.",
		Source:         "builtin:aegis-agentcap@1",
		Implementation: "agentcap.signed-reference-policy@1",
		Schema:         json.RawMessage(`{"type":"object","additionalProperties":false,"maxProperties":0}`),
		OutputSchema:   json.RawMessage(`{"type":"null"}`),
		Dependencies:   []string{},
		HealthProbe:    json.RawMessage(`{"kind":"authorization_policy"}`),
		Resources:      json.RawMessage(`{}`),
		Permissions:    []string{"project_member:editor_or_owner", "independent_owner_grant"},
		Enabled:        true,
	}
}
