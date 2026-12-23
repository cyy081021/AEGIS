package exportcheck

import (
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

const FixedControlInputsContract = "fixed-control-inputs@1"

func (p Plan) validateControlInputs() error {
	if p.ControlInputsContract == "" {
		return nil
	}
	if p.ControlInputsContract != FixedControlInputsContract ||
		p.resultProfile() != agentruntime.ResearchStep ||
		p.DelegationContract != SpecialistDelegationContract {
		return platform.Reason(platform.ErrInvalid, "unsupported_control_inputs_contract")
	}
	controls := p.controls()
	if len(controls) == 0 {
		return platform.Reason(platform.ErrInvalid, "control_inputs_require_fixed_controls")
	}
	for _, control := range controls {
		if err := contextmanager.ValidateArtifactBindings(control.inputs); err != nil {
			return platform.Reason(platform.ErrInvalid, "control_inputs_binding_invalid")
		}
	}
	return nil
}

func controlInputsGuidance(r run) string {
	p := r.plan
	if p.ControlInputsContract != FixedControlInputsContract ||
		p.resultProfile() != agentruntime.ResearchStep ||
		p.DelegationContract != SpecialistDelegationContract || r.ConversationID != 0 {
		return ""
	}
	guide := "Each available_controls entry includes inputs, the exact immutable artifact members already bound to that control. Preserve each binding's kind, id and version. To match its original bytes to a delivered source copy, compare inputs.sha256 with that source's original_sha256; equal digests show identical original bytes, not identical object identity or additional authorization. If a source is represented by a partial excerpt, only the delivered excerpt was seen; do not claim the full artifact content was supplied. These fixed inputs cannot be swapped. Do not infer a binding from a control or tool name, role alone, or a prior execution. "
	for _, tool := range p.Tools {
		if tool.ResponseInput != nil {
			guide = strings.Replace(guide, "These fixed inputs cannot be swapped.", "Inputs remain fixed except for the explicit response_input contract, which derives a new target artifact from the pinned template and a delivered observation.", 1)
			break
		}
	}
	return guide + materialQueryGuidance(p) + httpExperimentGuidance(p)
}
