package exportcheck

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

// This adapter recognises only the existing offline color-count contract.
// It supplies choices, never an order, expected result or model judgment.
const sampleControlPrefix = "measure_"
const sampleLabel = "本机颜色计数校验"

// This decision already passed the response schema. Only diagnose the
// exact fixed-counter mix-up. Never translate its argument into an action.
func (r run) misaddressedSample(step agentruntime.ResearchStepValue, raw json.RawMessage) bool {
	a := step.Action
	if a == nil || a.Tool != r1fixture.ToolBCounter || len(a.Arguments) != 1 ||
		r.Correction != nil || r.RefusalUsed || !r.plan.hasCommissionCheck() {
		return false
	}
	var name string
	if json.Unmarshal(a.Arguments["control"], &name) != nil || !r.canReaskDocumentAction(name) {
		return false
	}
	// Even empty extra fields, duplicate names and mixed decisions disqualify
	// a correction. The normal step decoder already verified the values.
	var fields, action map[string]json.RawMessage
	if agentruntime.ValidateUniqueJSON(raw) != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 4 ||
		fields["schema_version"] == nil || fields["kind"] == nil || fields["thought"] == nil ||
		json.Unmarshal(fields["action"], &action) != nil || len(action) != 2 || action["tool"] == nil || action["arguments"] == nil {
		return false
	}
	return slices.ContainsFunc(r.plan.Tools[1:], func(t ToolPlan) bool {
		return t.Control == name && t.Tool == a.Tool
	})
}

// Unlike an invalid model output, this reply is already a conversation
// message. Keep its decided round and the post-reply conversation revision.
func (s *Service) retrySampleChoice(ctx context.Context, r *run, proposal *Round, raw json.RawMessage) (bool, error) {
	if proposal.Delegation != 0 || proposal.Snapshot != r.CurrentSnapshot || proposal.State != "decided" ||
		proposal.conversation(r.ConversationID) != r.ConversationID || r.ConversationRevision < 1 {
		return false, nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err = s.fenceTx(ctx, tx, *r); err != nil {
		return false, err
	}
	sources, err := s.Conversation.DeliveredFixedCitations(ctx, tx, r.project, r.ConversationID, proposal.ID, proposal.Snapshot)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, platform.ErrConflict) ||
			errors.Is(err, platform.ErrInvalid) || errors.Is(err, platform.ErrForbidden) {
			return false, nil
		}
		return false, err
	}
	if len(sources) == 0 || len(sources) > agentruntime.MaxSourceCount {
		return false, nil
	}
	issue := &agentruntime.OutputIssue{Code: sampleControlAsArgument, Field: "action.tool"}
	return s.reserveCorrectionTx(ctx, tx, r, *r, issue, raw)
}

type LocalCheckOption struct {
	Ref           string `json:"ref"`
	Label         string `json:"label"`
	InputHint     string `json:"input_hint"`
	ProgramSHA256 string `json:"program_sha256"`
}

// The ref detects a stale choice. It is neither a grant nor a client-selected
// executable. Resolve the current fixed registration again at admission, then
// let startTx and normal action admission check all the usual fences.
func (s *Service) localCheckOption(ctx context.Context, tx *sql.Tx, project int64) (*LocalCheckOption, ToolPin, error) {
	pin, fence, blocker, err := s.readToolPin(ctx, tx, project, r1fixture.ToolBCounter)
	if err != nil || blocker != "" {
		return nil, ToolPin{}, err
	}
	decl, ok := r1fixture.LegacyDeclaration(r1fixture.ToolBCounter)
	if !ok || fence.Declaration != decl.Digest() {
		return nil, ToolPin{}, nil
	}
	key, err := json.Marshal(struct {
		Project int64
		Actor   string
		Fence   execution.FixtureFence
		Pin     ToolPin
	}{project, platform.Actor(ctx), fence, pin})
	if err != nil {
		return nil, ToolPin{}, err
	}
	return &LocalCheckOption{
		Ref: workflow.SHA256(string(key)), Label: sampleLabel,
		InputHint:     "仅处理所选资料中每行恰为 red 或 blue 的非空文本。其他资料仍可阅读。",
		ProgramSHA256: pin.Deployment,
	}, pin, nil
}

// Only a complete, unchanged, compatible sample can become stdin. There is
// no path, command, additional parameter or text supplied by the model.
func counterSample(text string) bool {
	rows := bufio.NewScanner(strings.NewReader(text))
	for rows.Scan() {
		switch rows.Text() {
		case "red", "blue":
		default:
			return false
		}
	}
	return text != "" && rows.Err() == nil
}

// These are projections from the saved controls, execution and closing source
// ledger. An allowed sample, a measurement and a cited result are distinct.
type CommissionCheckSummary struct {
	Label         string   `json:"label"`
	ProgramSHA256 string   `json:"program_sha256"`
	Samples       int      `json:"samples"`
	WithoutResult []string `json:"without_result"`
	// Absent without a closing list. Zero means the list exists and no
	// measured sample was cited together with its own execution output.
	PairedSamples *int `json:"paired_samples,omitempty"`
}

func (r run) observedSample(a Action) (CorpusEntry, bool) {
	if a.State != "observed" || a.ExecutionID <= 0 || a.Observation == nil || a.Observation.ObservationID <= 0 {
		return CorpusEntry{}, false
	}
	return r.plan.commissionSample(a)
}

// A selected original can be delivered without an independent reader action.
// Count only observations of the corresponding pinned measurement, even when
// two files have identical contents or display names.
func (r run) commissionCheckSummary() *CommissionCheckSummary {
	if !r.plan.hasCommissionCheck() {
		return nil
	}
	summary := &CommissionCheckSummary{Label: sampleLabel, ProgramSHA256: r.plan.Tools[1].Inputs[0].SHA256,
		Samples: len(r.plan.Tools) - 1, WithoutResult: []string{}}
	observed := make(map[string]bool)
	for _, a := range r.Actions {
		if item, ok := r.observedSample(a); ok {
			observed[item.Name] = true
		}
	}
	for _, t := range r.plan.Tools[1:] {
		for _, item := range r.plan.Corpus {
			if t.Control == sampleControlPrefix+item.Name && !observed[item.Name] {
				summary.WithoutResult = append(summary.WithoutResult, r.inputTitle(item))
			}
		}
	}
	return summary
}

type CommissionMeasurement struct {
	Label            string `json:"label"`
	InputIndex       int    `json:"input_index,omitempty"`
	OutputIndex      int    `json:"output_index,omitempty"`
	InputReferenced  bool   `json:"input_referenced"`
	OutputReferenced bool   `json:"output_referenced"`
	HasClosingList   bool   `json:"has_closing_list"`
}

func (r run) linkMeasurements(records []ReviewAction, draft *ReviewDraft) *int {
	paired := make(map[string]bool)
	for i, a := range r.Actions {
		item, ok := r.plan.commissionSample(a)
		if !ok {
			continue
		}
		m := &CommissionMeasurement{Label: r.inputTitle(item)}
		records[i].Input = &a.Inputs[2]
		records[i].Measurement = m
		if draft == nil || r.state != "finished" || a.State != "observed" || a.ExecutionID <= 0 || a.Observation == nil || a.Observation.ObservationID <= 0 {
			continue
		}
		m.HasClosingList = draft.StopSourceIndices != nil
		inputRole := r.plan.evidenceInputRole(a)
		for _, src := range draft.Sources {
			if src.Citation <= 0 {
				continue
			}
			if src.Role == inputRole && src.matchesInput(item.Artifact) {
				m.InputIndex = src.Citation
				m.InputReferenced = slices.Contains(draft.StopSourceIndices, src.Citation)
			}
			if src.matchesActionOutput(a) {
				m.OutputIndex = src.Citation
				m.OutputReferenced = slices.Contains(draft.StopSourceIndices, src.Citation)
			}
		}
		if m.InputReferenced && m.OutputReferenced {
			paired[item.Name] = true
		}
	}
	if draft == nil || r.state != "finished" || draft.StopSourceIndices == nil {
		return nil
	}
	n := len(paired)
	return &n
}

func writeCommissionMeasurements(b *strings.Builder, check *CommissionCheckSummary, actions []ReviewAction, markers []string) {
	fmt.Fprintf(b, "\n### %s\n\n本次允许校验 %d 项固定样本。程序 SHA-256 %s。\n\n", plain(check.Label), check.Samples, plain(check.ProgramSHA256))
	if check.WithoutResult != nil {
		fmt.Fprintf(b, "已取得实测结果 %d / %d 项。", check.Samples-len(check.WithoutResult), check.Samples)
		if len(check.WithoutResult) > 0 {
			fmt.Fprintf(b, "未取得实测结果的样本为 %s。", plain(strings.Join(check.WithoutResult, "、")))
		}
		b.WriteString("\n\n")
	}
	count := 0
	for _, a := range actions {
		m := a.Measurement
		if m == nil {
			continue
		}
		count++
		fmt.Fprintf(b, "- %s · 操作 #%d · %s", plain(m.Label), a.Ordinal, plain(a.State))
		if a.ExecutionID > 0 {
			fmt.Fprintf(b, " · 执行 #%d", a.ExecutionID)
		}
		if a.ObservationID > 0 {
			fmt.Fprintf(b, " · 观察 #%d", a.ObservationID)
		}
		for _, ref := range []struct {
			label string
			index int
			cited bool
		}{{"样本", m.InputIndex, m.InputReferenced}, {"实测输出", m.OutputIndex, m.OutputReferenced}} {
			if ref.index <= 0 {
				continue
			}
			fmt.Fprintf(b, " · 末轮%s #%d", ref.label, ref.index)
			if ref.cited {
				b.WriteString("（已引用）")
			} else if m.HasClosingList {
				b.WriteString("（未引用）")
			}
		}
		if m.OutputIndex == 0 {
			b.WriteString(" · 未核实末轮收到完整输出")
		} else if m.HasClosingList && !m.OutputReferenced && slices.Contains(markers, fmt.Sprintf("#%d", m.OutputIndex)) {
			b.WriteString(" · 答复文字中出现同号数字，仅供对照，未补入正式引用")
		}
		b.WriteByte('\n')
	}
	if count == 0 {
		b.WriteString("尚无登记的本机校验操作。\n")
	}
	b.WriteString("\n以上记录供核对执行和引用。结论是否成立仍需对照样本、输出和适用范围。\n")
}

func sampleControl(pin ToolPin, item CorpusEntry) ToolPlan {
	sample := item.Artifact
	sample.Role = "fixture-input"
	return ToolPlan{Control: sampleControlPrefix + item.Name, Tool: r1fixture.ToolBCounter,
		Version: commissionToolVersion, Inputs: []workflow.ArtifactBinding{pin.Program, pin.ProtocolInput, sample}}
}

// Keep source creation, experiment context, citation guidance and the final
// report on the same identity. Never rewrite the original or its digest.
func (p Plan) evidenceInputRole(a Action) string {
	if p.IncludeOriginals {
		if sample, ok := p.commissionSample(a); ok {
			return "read_" + sample.Name + "-input"
		}
	}
	return a.contextRole("input")
}

// Match the action to the specific registered sample, not just an equal
// digest. When attached in full, that exact sample already has a document
// role in the seed. The receipt and the stdout keep their own execution IDs.
func (p Plan) commissionSample(a Action) (CorpusEntry, bool) {
	if a.Capability == r1fixture.ToolBCounter && p.isMaterialCommission() && len(p.Tools) > 1 {
		for _, t := range p.Tools[1:] {
			if t.Control == a.Control && slices.Equal(a.Inputs, t.Inputs) {
				for _, item := range p.Corpus {
					if t.Control == sampleControlPrefix+item.Name {
						return item, true
					}
				}
			}
		}
	}
	return CorpusEntry{}, false
}

// Identify the precise extended document plan from its existing pins. Other
// multi-tool profiles retain their own projection and admission rules.
func (p Plan) hasCommissionCheck() bool {
	if len(p.Tools) < 2 || len(p.Tools[1].Inputs) != 3 || len(p.Tools) > 1+len(p.Corpus) {
		return false
	}
	pin := ToolPin{Program: p.Tools[1].Inputs[0], ProtocolInput: p.Tools[1].Inputs[1]}
	if pin.Program.Role != "program" || pin.ProtocolInput.Role != "protocol" {
		return false
	}
	i := 1
	for _, item := range p.Corpus {
		t := p.Tools[i]
		if t.Control != sampleControlPrefix+item.Name {
			continue
		}
		expected := sampleControl(pin, item)
		if t.ResponseInput != nil || t.Tool != expected.Tool || t.Version != expected.Version || !slices.Equal(t.Inputs, expected.Inputs) {
			return false
		}
		i++
		if i == len(p.Tools) {
			return true
		}
	}
	return false
}
