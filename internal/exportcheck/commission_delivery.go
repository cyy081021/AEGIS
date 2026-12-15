package exportcheck

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/question"
)

// CommissionDelivery is built from the authorized run and its ledger at read
// time. It does not store a second run state or award goal-level acceptance.
type CommissionDelivery struct {
	LocalCheck         *CommissionCheckSummary `json:"local_check,omitempty"`
	CorrectionNote     string                  `json:"correction_note,omitempty"`
	BudgetView         *CommissionBudgetView   `json:"budget_view,omitempty"`
	AuthorizationScope string                  `json:"authorization_scope,omitempty"`
	IncludeOriginals   bool                    `json:"include_originals,omitempty"`
	Progress           string                  `json:"progress"`
	Answer             string                  `json:"answer"`
	Next               string                  `json:"next"`
	QuestionCount      int                     `json:"question_count"`
	BoundDecisions     int                     `json:"bound_decisions"`
	ReadCount          int                     `json:"read_count"`
	Inputs             []DeliveryInput         `json:"inputs"`
	MissingCitations   []int                   `json:"missing_citations,omitempty"`
	UnlistedMarkers    []string                `json:"unlisted_markers,omitempty"`
	StageQuestions     []ReviewQuestion        `json:"stage_questions,omitempty"`
}

// Only describe the actual terminal call. Neither an earlier successful call
// nor a provider's error text can establish what happened to this one.
func (d *CommissionDelivery) explainStoppedCall(v View) (Round, bool) {
	n := len(v.Invocations)
	if n == 0 || (v.State != "blocked" && v.State != "unknown") {
		return Round{}, false
	}
	last := v.Invocations[n-1]
	if last.ID <= 0 || last.Snapshot <= 0 || last.Snapshot != v.CurrentSnapshot ||
		last.conversation(v.ConversationID) != v.ConversationID || last.Delegation != 0 ||
		v.Reason != "invocation_"+last.State || (v.State == "unknown") != (last.State == "unknown") {
		return Round{}, false
	}
	var one CommissionBudgetView
	code, headersOnly := one.meterRound(last)
	confirmed := one.Metering.SentConfirmedCalls == 1
	switch last.State {
	case "invalid_output":
		// Use the recorded finish signal only for a complete response from
		// the pinned deployment. Token counts alone do not establish a cutoff.
		if last.lengthStop && len(one.Models) == 1 && one.Models[0].Matched == 1 {
			d.Answer = fmt.Sprintf("第 %d 次调用因长度限制停止生成，未形成最终答复。", n)
			if used := one.Usage.Output; used != nil && *used >= 0 {
				d.Answer += fmt.Sprintf("服务报告该次输出 %d 个 token。", *used)
				if reasoning := one.Usage.Reasoning; *used > 0 && reasoning != nil && *reasoning == *used {
					d.Answer += "服务将这些输出全部计入推理。"
				}
			}
			d.Next = "已保留此前的操作记录。截断内容未被采纳，请核对现有依据还能回答哪些问题。"
		}
		return last, confirmed
	case "input_rejected":
		if one.Metering.NotSentCalls != 1 {
			return Round{}, false
		}
		d.Answer = "尚未形成最终答复。"
		d.Next = "请核对所选服务的连接和请求配置。仅凭当前记录无法区分连接失败与输入限制。"
	case "provider_error", "timed_out", "refused", "unknown":
	default:
		return Round{}, false
	}
	sent := "是否发出尚未确认"
	switch {
	case one.Metering.NotSentCalls == 1:
		sent = "在发送前停止，确认未发出"
	case confirmed:
		sent = "已发出"
		if code != 0 {
			sent += fmt.Sprintf("，所连接的接口返回 HTTP %d", code)
		}
		if headersOnly {
			sent += "，仅确认收到响应头，未确认完整响应"
		}
	}
	usage := "用量缺失"
	if one.Usage.ReportedCalls == 1 {
		usage = "已收到用量报告"
	} else if one.Usage.InvalidCalls == 1 {
		usage = "用量记录无效"
	}
	d.Answer += fmt.Sprintf("第 %d 次调用%s。该次%s，费用未确认。", n, sent, usage)
	if last.State == "provider_error" {
		d.Next = "请保留已有的材料读取记录，核对服务回执后再决定是否重新提交。"
	}
	return last, confirmed
}

// The same pinned original may arrive via a read or an observed measurement.
// Never infer a binding from the name of a control or from equal text alone.
func (r run) matchesDocumentPin(item CorpusEntry, pin contextmanager.FixedSourceV2, length int64) bool {
	if length <= 0 {
		return false
	}
	expected := item.documentPin(length)
	if pin.Role != expected.Role && !r.plan.IncludeOriginals && r.plan.hasCommissionCheck() {
		for _, a := range r.Actions {
			if sample, ok := r.observedSample(a); ok && sample.Name == item.Name && sample.Artifact == item.Artifact {
				expected.Role = r.plan.evidenceInputRole(a)
				break
			}
		}
	}
	return reflect.DeepEqual(pin, expected)
}

// The input of an interrupted request is separate from both a successful
// reader action and a citation in an accepted answer.
func (d *CommissionDelivery) matchInterruptedInputs(r run, ordinal int, pins []contextmanager.FixedSourceV2) {
	matched := 0
	for i := range d.Inputs {
		item := &d.Inputs[i]
		for _, pin := range pins {
			if pin.Range != nil && r.matchesDocumentPin(item.CorpusEntry, pin, pin.Range.End) {
				item.InterruptedRequest = ordinal
				matched++
				break
			}
		}
	}
	if matched > 0 {
		d.Answer += fmt.Sprintf("已核对本次请求输入中的 %d / %d 项原文。无法据此判断模型是否使用了这些内容。", matched, len(d.Inputs))
	}
}

// Only the verified first source of the initial snapshot can supply this
// text. Anchor the heading to the entire fixed goal, since either field can
// itself contain headings and newlines. Never infer it from model replies.
func (r run) commissionScope(sources []contextmanager.ResolvedFixedSource) string {
	if len(sources) == 0 || !isCommissionBrief(sources[0]) || r.GoalLabel == "" || r.GoalLabel != r.plan.Purpose {
		return ""
	}
	return scopeFromBrief(sources[0].Content, r.GoalLabel)
}

type DeliveryInput struct {
	CorpusEntry
	Label              string  `json:"label"`
	Observations       []int64 `json:"observations,omitempty"`
	InterruptedRequest int     `json:"interrupted_request,omitempty"`
	// Only the selected artifact itself. Output and observation citations
	// remain distinct in the closing source list.
	FinalIndices []int `json:"final_indices,omitempty"`
	CitedIndices []int `json:"cited_indices,omitempty"`
	// A reader's output can contain just an excerpt. Keep its identity
	// and citation separate even when the reader returned the entire text.
	CitedOutputIndices []int           `json:"cited_output_indices,omitempty"`
	QuoteChecks        []DeliveryQuote `json:"quote_checks,omitempty"`
}

func inputLabel(entry CorpusEntry) string {
	prefix, part, ok := strings.Cut(entry.Name, "_")
	if ok && strings.HasPrefix(prefix, "m") && len(prefix) > 1 &&
		strings.Trim(prefix[1:], "0123456789") == "" {
		if part == "body" {
			return "材料 " + prefix[1:] + " 的正文"
		}
		if part == fmt.Sprintf("a%d", entry.Artifact.ID) {
			return fmt.Sprintf("材料 %s 的附件 %d", prefix[1:], entry.Artifact.ID)
		}
	}
	return entry.Name
}

// Match the retained original, never an output that happens to contain
// similar text, a converted representation or another edition.
func (source ReviewSource) matchesInput(pin contextmanager.ArtifactBinding) bool {
	return source.Kind == "artifact" && source.ID == pin.ID && source.Version == pin.Version &&
		source.Representation == "original_excerpt" && source.Range != nil && source.Range.Start == 0 &&
		source.Range.End > 0 && source.ExcerptSHA256 != "" && source.ExcerptSHA256 == pin.SHA256
}

// Bind the entire recorded stdout of one execution. Two inputs can produce
// identical bytes, so neither text nor the digest alone identifies an action.
func (source ReviewSource) matchesActionOutput(a Action) bool {
	o, ref := a.Observation, source.Output
	return source.Kind == "execution_output" && source.Role == a.Control+"-stdout" &&
		ref != nil && ref.ExecutionID == a.ExecutionID && ref.Role == "stdout" && ref.Ordinal == 0 &&
		o != nil && o.ArtifactID > 0 && o.ArtifactVersion > 0 && source.ID == o.ArtifactID && source.Version == o.ArtifactVersion &&
		source.Representation == "original_excerpt" && source.Range != nil && source.Range.Start == 0 &&
		source.Range.End == o.ByteLength && o.ByteLength > 0 && len(o.SHA256) == 64 && source.ExcerptSHA256 == o.SHA256
}

func (r run) inputTitle(entry CorpusEntry) string {
	if title := r.InputTitles[entry.Name]; title != "" {
		return title
	}
	return inputLabel(entry)
}

var hashNumber = regexp.MustCompile(`#[0-9]+`)

// Report a literal discrepancy for the reader. A number may be a business
// identifier. It can never create a citation, reject an answer or certify a
// claim. Keep the original spelling (including leading zeros).
func unlistedMarkers(draft *ReviewDraft) []string {
	seen := make(map[string]bool)
	for _, id := range draft.StopSourceIndices {
		seen["#"+strconv.Itoa(id)] = true
	}
	var markers []string
	for _, marker := range hashNumber.FindAllString(draft.Summary, -1) {
		if !seen[marker] {
			markers = append(markers, marker)
			seen[marker] = true
		}
	}
	return markers
}

// A repeated or failed action must not inflate coverage in either the list
// or the report. In particular, a familiar control name alone is not a read.
func (a Action) readReceiptFor(entry CorpusEntry) bool {
	return a.Capability == MaterialReadTool && a.Control == "read_"+entry.Name &&
		slices.Contains(a.Inputs, entry.Artifact) && a.ExecutionID > 0 && a.State == "observed" &&
		a.Observation != nil && a.Observation.ObservationID > 0 && a.Observation.ExitCode == 0
}

// List only what this checkpoint establishes. Do not load a conversation,
// a report or source text per row. A request to attach is not proof of delivery.
func (r run) historySummary() RunSummary {
	h := r.summary()
	if !h.MaterialCommission {
		return h
	}
	if r.state == "blocked" {
		cause, _ := commissionBlock(r.Reason, r.plan.IncludeOriginals)
		if r.Reason == "invocation_input_rejected" {
			// The history list has no transport receipts to distinguish
			// input limits from a connection failure before send.
			cause = "本轮请求未被接纳"
		}
		h.Progress = cause + "，已保留阶段记录"
	}
	n := len(r.plan.Corpus)
	if r.plan.IncludeOriginals {
		h.ReadingSummary = fmt.Sprintf("请求首轮随附 %d 项原文", n)
	} else {
		read := 0
		for _, entry := range r.plan.Corpus {
			for _, a := range r.Actions {
				if a.readReceiptFor(entry) {
					read++
					break
				}
			}
		}
		h.ReadingSummary = fmt.Sprintf("按需选读 · %d / %d 项有读取回执", read, n)
	}
	if check := r.commissionCheckSummary(); check != nil {
		h.ReadingSummary += fmt.Sprintf(" · 已实测 %d / %d 项样本", check.Samples-len(check.WithoutResult), check.Samples)
	}
	h.ReadingSummary += fmt.Sprintf(" · 已记录 %d 次模型调用", len(r.Invocations))
	return h
}

func commissionBlock(reason string, attached bool) (cause, next string) {
	switch reason {
	case "invocation_invalid_output", "research_step_malformed":
		return "模型输出未通过校验", "仅凭当前记录无法确定具体原因。请核对调用回执和已有的材料读取记录。"
	case "control_arguments_unsupported":
		return "本轮操作携带了不支持的参数", "该操作没有执行。请对照已取得的回执核实答复范围。"
	case "invocation_input_rejected":
		next = "请核对模型输入限制和本轮请求记录。"
		if attached {
			next = "本次选择了随委托发送原文。请核对模型容量和请求记录，必要时改用按需读取。"
		}
		return "本轮输入未通过检查", next
	case "invocation_provider_error":
		return "模型服务调用失败", "请查看失败调用的回执，核对请求是否送达、费用是否已确认。此前的读取记录仍可查看。"
	case "invocation_refused":
		return "模型服务拒绝了本轮请求", "请核对请求与拒绝记录。此前的读取记录仍可查看。"
	case "invocation_timed_out":
		return "等待模型调用超时", "请先核对本轮调用状态和用量，再决定是否重新提交。"
	default:
		return "委托受阻", "请先查看停止原因和过程记录。已保存的材料回执与问题判定仍可核对。"
	}
}

func describeCommission(r run, draft *ReviewDraft) *CommissionDelivery {
	out := &CommissionDelivery{IncludeOriginals: r.plan.IncludeOriginals, Progress: commissionProgress(r.state, r.Reason)}
	out.LocalCheck = r.commissionCheckSummary()
	if out.LocalCheck != nil {
		out.CorrectionNote = r.documentCorrectionNote()
	}
	var questions []ReviewQuestion
	if draft != nil {
		questions = draft.Questions
		if r.state == "finished" {
			out.UnlistedMarkers = unlistedMarkers(draft)
		}
		for _, index := range draft.StopSourceIndices {
			if !slices.ContainsFunc(draft.Sources, func(s ReviewSource) bool { return s.Citation == index }) {
				out.MissingCitations = append(out.MissingCitations, index)
			}
		}
	} else {
		// Keep partial work visible without manufacturing a closing draft.
		out.StageQuestions = reviewQuestions(r.ledger)
		questions = out.StageQuestions
	}
	out.QuestionCount = len(questions)
	for _, q := range questions {
		if q.LegacyLabelOnly || len(q.LabelOnlyChecks) > 0 {
			continue
		}
		for _, check := range q.Checks {
			if check.Evidence != nil && ((q.State == string(question.Answered) && check.Outcome == string(question.Supports)) ||
				(q.State == string(question.Refuted) && check.Outcome == string(question.Contradicts))) {
				out.BoundDecisions++
				break
			}
		}
	}

	for _, entry := range r.plan.Corpus {
		item := DeliveryInput{CorpusEntry: entry, Label: r.inputTitle(entry)}
		for _, a := range r.Actions {
			if !a.readReceiptFor(entry) {
				continue
			}
			item.Observations = append(item.Observations, a.Observation.ObservationID)
			if r.state == "finished" && draft != nil {
				for _, source := range draft.Sources {
					if source.Citation > 0 && source.matchesActionOutput(a) && slices.Contains(draft.StopSourceIndices, source.Citation) {
						item.CitedOutputIndices = append(item.CitedOutputIndices, source.Citation)
					}
				}
			}
		}
		if len(item.Observations) > 0 {
			out.ReadCount++
		}
		if draft != nil {
			for _, s := range draft.Sources {
				if !s.matchesInput(entry.Artifact) {
					continue
				}
				item.FinalIndices = append(item.FinalIndices, s.Citation)
				if slices.Contains(draft.StopSourceIndices, s.Citation) {
					item.CitedIndices = append(item.CitedIndices, s.Citation)
				}
			}
		}
		out.Inputs = append(out.Inputs, item)
	}

	// A failed turn never produced a final answer. Report what stopped the
	// run first, even if none of the selected documents were read.
	if r.state == "blocked" && draft == nil {
		cause, next := commissionBlock(r.Reason, out.IncludeOriginals)
		out.Answer = cause + "，尚未形成最终答复。"
		out.Next = next
		return out
	}
	hasReply := draft != nil && strings.TrimSpace(draft.Summary) != ""
	switch {
	case out.QuestionCount == 0 && hasReply && out.LocalCheck != nil:
		out.Answer = "模型已给出答复。请对照样本和实测输出核实判断及适用范围。"
		if len(out.LocalCheck.WithoutResult) == out.LocalCheck.Samples {
			out.Answer = "模型已给出答复，本次没有取得实测结果。"
		}
	case out.QuestionCount == 0 && hasReply:
		out.Answer = "模型已给出答复，未记录研究问题。答复仍需对照原文核实。"
	case out.QuestionCount == 0:
		out.Answer = "未记录研究问题，暂时无法核对目标是否得到回答。"
	case out.BoundDecisions == 0:
		out.Answer = "已记录问题，暂无绑定固定证据的明确判定。"
	default:
		out.Answer = fmt.Sprintf("已记录 %d 个问题，其中 %d 个有可追溯的判定。整项目标仍待核对。", out.QuestionCount, out.BoundDecisions)
	}
	switch {
	case len(out.MissingCitations) > 0:
		out.Next = "收尾引用有缺口，请先核对缺失的来源编号。"
	case r.state == "unknown":
		out.Next = "运行结果未知，请先核对已有回执，避免重复提交。"
	case r.state == "cancelling":
		out.Next = "已请求终止，等待后端确认在途工作的状态。"
	case active(r.state):
		out.Next = "当前为阶段记录，暂时无需操作。"
	case r.state == "cancelled":
		out.Next = "已终止本次委托。可查看终止前的记录。"
	case r.state == "budget_exhausted":
		out.Next = "请核对所达到的运行限制和已有记录，再决定是否另行委托。"
	case r.state == "finished" && !hasReply:
		out.Next = "没有收到答复正文。请核对已保存的问题和读取记录，不能据此认定目标已达成。"
	case (out.IncludeOriginals || out.LocalCheck != nil) && draft != nil && slices.ContainsFunc(out.Inputs, func(i DeliveryInput) bool { return len(i.FinalIndices) == 0 }):
		out.Next = "部分原文未在末轮送达清单中得到核实，请核对缺口是否影响答复。"
	case out.LocalCheck != nil && len(out.LocalCheck.WithoutResult) > 0:
		out.Next = "部分样本没有实测结果，请核对答复是否限定了适用范围。"
	case !out.IncludeOriginals && out.LocalCheck == nil && out.ReadCount < len(out.Inputs):
		out.Next = "请核对未取得读取回执的材料是否影响目标，再决定是否需要补充委托。"
	case hasReply && len(draft.StopSourceIndices) == 0:
		out.Next = "没有可核对的收尾引用编号。请在采纳答复前核对原始材料。"
	case hasReply && out.QuestionCount == 0:
		out.Next = "请按引用编号查看材料，确认所引内容是否支持答复。"
	case out.QuestionCount == 0 || out.BoundDecisions < out.QuestionCount:
		out.Next = "请核对仍缺的依据，保留尚不能判断的部分。"
	default:
		out.Next = "请逐项核对判定、适用条件与原始依据，再决定能否采纳。"
	}
	return out
}

func commissionProgress(state, reason string) string {
	switch state {
	case "finished":
		return "运行已结束"
	case "cancelled":
		return "已取消，以下为停止前留存的记录"
	case "cancelling":
		return "正在取消，在途工作尚未确认停止"
	case "blocked":
		return "运行受阻，已保留阶段记录"
	case "needs_evidence":
		return "缺少证据，已保留阶段记录"
	case "budget_exhausted":
		switch reason {
		case "wall_budget":
			return "已达运行时间上限，已保留阶段记录"
		case "model_calls", "question_budget_reached":
			return "已达模型调用次数上限，已保留阶段记录"
		case "tool_deadline":
			return "剩余时间不足以启动工具，已保留阶段记录"
		case "execution_or_followup_budget":
			return "执行次数或后续模型调用额度不足"
		}
		return "已达到运行限制，详见停止原因"
	case "unknown":
		return "运行结果未知"
	}
	if active(state) {
		return "运行中，当前为阶段记录"
	}
	return "请核对运行状态"
}

// Preserve paragraphs in the answer while keeping model text out of the
// report's own heading, link, table and list syntax. Never render it as Markdown.
func writeCommissionAnswer(b *strings.Builder, answer string) {
	b.WriteString("## 模型答复（待核实）\n\n")
	if !strings.ContainsAny(answer, "\r\n") {
		b.WriteString(plain(answer))
		b.WriteString("\n\n")
		return
	}
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", " ").Replace(answer), "\n")
	for i, line := range lines {
		b.WriteByte('>')
		line = strings.TrimRight(line, " ")
		if line != "" {
			b.WriteByte(' ')
			body := strings.TrimLeft(line, " ")
			b.WriteString(strings.Repeat("&nbsp;", len(line)-len(body)))
			if strings.Trim(body, "=") == "" {
				// A row of equals signs turns the preceding line into a heading.
				b.WriteString(strings.Repeat("&#61;", len(body)))
			} else {
				b.WriteString(plain(body))
			}
			if i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
				b.WriteString("  ")
			}
		}
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
}

func writeCommissionDelivery(b *strings.Builder, brief ReviewBrief) {
	d := brief.Delivery
	final := brief.Draft != nil && brief.Run.State == "finished" && strings.TrimSpace(brief.Draft.Summary) != ""
	title := "研究委托阶段记录"
	if final {
		title = "研究委托报告"
	}
	fmt.Fprintf(b, "# %s\n\n**原始目标**　%s\n\n委托 #%d · 版本 %d · %s\n\n",
		title, plain(brief.Run.GoalLabel), brief.Run.ID, brief.Run.Revision, plain(d.Progress))
	if d.AuthorizationScope != "" {
		fmt.Fprintf(b, "**委托人填写的授权范围**　%s\n\n", plain(d.AuthorizationScope))
		b.WriteString("本次操作受固定输入和工具授权限制。文字要求由模型理解，系统未逐条强制执行。\n\n")
	} else {
		b.WriteString("未能从原始委托核实授权范围，请核对原始记录。\n\n")
	}
	if len(brief.LedgerCorrections) > 0 {
		b.WriteString("**有问题判定更正。** 请先核对附录中的更正记录和当前判定。模型答复按原文保留。\n\n")
	}
	if brief.Draft != nil && brief.Run.State == "finished" {
		delivered, cited, viaReader := 0, 0, 0
		var missing []string
		for _, item := range d.Inputs {
			if len(item.FinalIndices) > 0 {
				delivered++
			} else if len(missing) < 3 {
				// Short headings in the opening are for navigation only. Keep the
				// full labels and pinned identifiers in the coverage section.
				missing = append(missing, plain(readingTitle(item.Label)))
			}
			if len(item.CitedIndices) > 0 {
				cited++
			}
			if len(item.CitedOutputIndices) > 0 {
				viaReader++
			}
		}
		fmt.Fprintf(b, "**答复依据范围**　末轮原文送达 %d / %d 项，", delivered, len(d.Inputs))
		if brief.Draft.StopSourceIndices == nil {
			b.WriteString("无收尾引用清单。")
		} else {
			fmt.Fprintf(b, "答复直接引用 %d / %d 项。", cited, len(d.Inputs))
			if viaReader > 0 {
				fmt.Fprintf(b, "答复引用了 %d 项材料的读取输出。", viaReader)
				if cited > 0 {
					b.WriteString("两项计数可包含同一份材料。")
				}
			}
		}
		if delivered < len(d.Inputs) {
			b.WriteString("末轮缺少的原文包括" + strings.Join(missing, "、"))
			if more := len(d.Inputs) - delivered - len(missing); more > 0 {
				fmt.Fprintf(b, "，另有 %d 项", more)
			}
			b.WriteString("。请对照材料清单核实版本与缺口是否影响判断。")
		}
		b.WriteString("引用工具输出或观察不计入直接引用。\n\n")
		if check := d.LocalCheck; check != nil && check.WithoutResult != nil {
			measured := check.Samples - len(check.WithoutResult)
			fmt.Fprintf(b, "**实测依据**　已实测 %d / %d 项样本。", measured, check.Samples)
			if n := check.PairedSamples; n != nil && measured > 0 {
				fmt.Fprintf(b, "其中 %d 项同时引用了样本和对应输出。", *n)
				if *n < measured {
					b.WriteString("部分实测依据未成对引用，请核对这些结果是否影响判断。")
				}
			}
			b.WriteString("\n\n")
		}
	}
	if final {
		writeCommissionAnswer(b, brief.Draft.Summary)
		writeAnswerReferences(b, brief.Draft, d)
	}
	b.WriteString("## 委托结果与限制\n\n")
	fmt.Fprintf(b, "- 回答依据　%s\n- 建议　%s\n", plain(d.Answer), plain(d.Next))
	if d.CorrectionNote != "" {
		fmt.Fprintf(b, "- 格式更正　%s\n", plain(d.CorrectionNote))
	}
	if budget := d.BudgetView; budget != nil {
		m, u := budget.Metering, budget.Usage
		fmt.Fprintf(b, "- 运行限制　时间上限 %d 秒，调用记录 %d / %d 次，已接纳行动 %d / %d 次。\n",
			budget.Configured.WallSeconds, m.RecordedCalls, budget.Enforced.MaxModelCalls, m.AdmittedActions, budget.Enforced.MaxExecutions)
		if m.UnknownResults > 0 {
			fmt.Fprintf(b, "- 仍有 %d 次调用结果未知。停止本次委托不能证明已发请求已撤销或未产生费用。\n", m.UnknownResults)
		}
		fmt.Fprintf(b, "- 发送回执　已发送 %d 次，未发送 %d 次，未确认 %d 次。用量已报告 %d 次，缺失 %d 次，无效 %d 次。\n",
			m.SentConfirmedCalls, m.NotSentCalls, m.UnconfirmedCalls, u.ReportedCalls, u.MissingCalls, u.InvalidCalls)
		for _, model := range budget.Models {
			fmt.Fprintf(b, "- 云端请求　%s / %s，推理设置 %s。派发记录 %d 次，收到 HTTP 200 且型号匹配的完整响应 %d 次。\n",
				plain(model.Provider), plain(model.Model), plain(model.Mode), model.Recorded, model.Matched)
		}
		if limit := budget.Configured.CostBudget; limit != "" {
			fmt.Fprintf(b, "- 委托人填写的费用额度 %s 仅作记录，未强制执行。\n", plain(limit))
		}
		if !budget.Cost.Available {
			fmt.Fprintf(b, "- 费用　%s\n", plain(budget.Cost.Reason))
		}
	}
	b.WriteString("- 独立复核与签收　请按单项发现查看具名记录。本报告未核验整项委托的签收状态。\n")
	if len(brief.ModelFindings) == 0 {
		b.WriteString("- 当前未登记候选发现。不能据此认定目标达成或不存在问题。\n")
	} else {
		b.WriteString("- 模型登记的发现是候选判断。请核查其证据和独立复核记录。\n")
	}
	questions := d.StageQuestions
	if brief.Draft != nil {
		questions = brief.Draft.Questions
	}
	if len(questions) > 0 {
		b.WriteString("\n### 已记录的问题与判定\n\n")
		for _, q := range questions {
			label := "尚无定论"
			switch question.State(q.State) {
			case question.Answered:
				label = "原陈述获支持"
			case question.Refuted:
				label = "原陈述被反驳"
			case question.Unanswerable:
				label = "现有条件无法回答"
			}
			fmt.Fprintf(b, "- %s · %s · %s", plain(q.Key), label, plain(q.Statement))
			if q.LegacyLabelOnly || len(q.LabelOnlyChecks) > 0 {
				b.WriteString("（含未绑定来源的旧记录）")
			}
			b.WriteByte('\n')
			if q.Reason != "" {
				fmt.Fprintf(b, "  - 记录原因　%s\n", plain(q.Reason))
			}
		}
	}
	if len(d.MissingCitations) > 0 {
		fmt.Fprintf(b, "\n**来源缺口**　以下收尾编号未匹配送达清单　%s\n", ints(d.MissingCitations))
	}
	if d.LocalCheck != nil {
		writeCommissionMeasurements(b, d.LocalCheck, brief.RecordedActions, d.UnlistedMarkers)
	}
	b.WriteString("\n### 材料覆盖\n\n")
	if d.IncludeOriginals {
		b.WriteString("本次委托要求首轮附上所选原文。")
		if brief.Draft == nil && !slices.ContainsFunc(d.Inputs, func(item DeliveryInput) bool { return item.InterruptedRequest > 0 }) {
			b.WriteString("尚无收尾记录，不能据此确认原文实际送达。")
		}
		fmt.Fprintf(b, "另有 %d 项取得独立工具读取回执。\n\n", d.ReadCount)
	} else if d.LocalCheck != nil {
		fmt.Fprintf(b, "单独读取原文 %d / %d 项。实测也可送达样本原文，两种操作分开计数。\n\n", d.ReadCount, len(d.Inputs))
	} else {
		fmt.Fprintf(b, "%d / %d 项有成功的读取回执。回执不能证明逐字理解或结论正确。\n\n", d.ReadCount, len(d.Inputs))
	}
	for _, item := range d.Inputs {
		fmt.Fprintf(b, "- %s · v%d", plain(item.Label), item.Artifact.Version)
		if len(item.Observations) > 0 {
			b.WriteString(" · 有工具读取回执")
		} else if d.LocalCheck != nil && !d.IncludeOriginals {
			b.WriteString(" · 未单独读取")
		} else if !d.IncludeOriginals {
			b.WriteString(" · 未见成功读取回执")
		}
		if brief.Draft == nil && item.InterruptedRequest > 0 {
			fmt.Fprintf(b, " · 第 %d 次调用输入含完整原文", item.InterruptedRequest)
		}
		if brief.Draft != nil {
			if len(item.FinalIndices) > 0 {
				fmt.Fprintf(b, " · 末轮原文编号 %s", ints(item.FinalIndices))
				if d.LocalCheck != nil && len(item.FinalIndices) > 1 {
					b.WriteString("（同一版本只计一项）")
				}
			} else {
				b.WriteString(" · 末轮未匹配完整原文")
			}
			if len(item.CitedIndices) > 0 {
				fmt.Fprintf(b, " · 收尾直接引用原文 %s", ints(item.CitedIndices))
			} else if brief.Draft.StopSourceIndices != nil {
				b.WriteString(" · 未见收尾直接引用原文")
			}
			for _, index := range item.CitedOutputIndices {
				fmt.Fprintf(b, " · 引用读取输出 #%d", index)
			}
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n读取记录、末轮送达和收尾引用分别计算。引用输出或观察不会算作直接引用原文。没有收尾记录时，不推断先前各轮的引用情况。\n\n")
	b.WriteString("---\n\n## 复核附录 · 固定版本与运行记录\n\n")
	for _, item := range d.Inputs {
		fmt.Fprintf(b, "- %s · %s · 制品 #%d v%d", plain(item.Label), plain(item.Name), item.Artifact.ID, item.Artifact.Version)
		if len(item.Observations) > 0 {
			fmt.Fprintf(b, " · 观察 %v", item.Observations)
		}
		fmt.Fprintf(b, "\n  - SHA-256 %s\n", plain(item.Artifact.SHA256))
	}
	b.WriteByte('\n')
}

// Render closing citations in the order used by the model. A closing list is
// evidence for the answer as a whole, not a claim-to-source alignment.
func writeAnswerReferences(b *strings.Builder, draft *ReviewDraft, delivery *CommissionDelivery) {
	if len(delivery.UnlistedMarkers) != 0 {
		fmt.Fprintf(b, "**请核对正文编号**　%s 出现在答复文字中，未列入收尾引用。它们也可能是业务编号。下方仅列实际登记的引用。\n\n",
			plain(strings.Join(delivery.UnlistedMarkers, "、")))
	}
	if len(draft.StopSourceIndices) == 0 {
		b.WriteString("未记录供核对的答复引用。请勿把送达清单视为模型已引用的依据。\n\n")
		return
	}
	fmt.Fprintf(b, "答复所引的本轮来源编号　%s\n\n", ints(draft.StopSourceIndices))
	hasQuotes := false
	for _, index := range draft.StopSourceIndices {
		fmt.Fprintf(b, "- #%d　", index)
		i := slices.IndexFunc(draft.Sources, func(s ReviewSource) bool { return s.Citation == index })
		if i < 0 || slices.Contains(delivery.MissingCitations, index) {
			b.WriteString("未匹配送达清单\n")
			continue
		}
		source := draft.Sources[i]
		original := slices.IndexFunc(delivery.Inputs, func(item DeliveryInput) bool {
			return slices.Contains(item.CitedIndices, index) && source.matchesInput(item.CorpusEntry.Artifact)
		})
		if original >= 0 {
			fmt.Fprintf(b, "%s · 固定原文 v%d", plain(delivery.Inputs[original].Label), source.Version)
		} else {
			kind := source.Kind
			switch source.Kind {
			case "execution_output":
				kind = "工具输出"
			case "observation":
				kind = "观察"
			case "material":
				kind = "材料记录"
			case "artifact":
				kind = "未匹配完整原文的制品"
			}
			fmt.Fprintf(b, "%s #%d v%d", plain(kind), source.ID, source.Version)
		}
		if r := source.Range; r != nil {
			fmt.Fprintf(b, " · 字节 [%d, %d)", r.Start, r.End)
		}
		if source.Kind == "execution_output" {
			for _, item := range delivery.Inputs {
				if slices.Contains(item.CitedOutputIndices, index) {
					fmt.Fprintf(b, " · 读取自 %s v%d，输出可能仅含摘录", plain(item.Label), item.Artifact.Version)
					break
				}
			}
		}
		b.WriteByte('\n')
		if original >= 0 {
			for _, q := range delivery.Inputs[original].QuoteChecks {
				if q.Citation == index {
					fmt.Fprintf(b, "  - 引句「%s」　%s\n", plain(q.Text), q.description())
					hasQuotes = true
				}
			}
		}
	}
	if hasQuotes {
		b.WriteString("\n引句核对仅比对连续文字。请查看前后文，判断原文是否支持答复。\n")
	}
	b.WriteString("\n以上是整段答复的引用，尚未逐句核实。可在工作台打开相应的固定原文，按附录中的版本及摘要复核。\n\n")
}
