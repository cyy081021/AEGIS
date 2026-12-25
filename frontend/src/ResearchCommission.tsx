import { useEffect, useRef, useState, type FormEvent } from "react";
import { CommissionHistory } from "./CommissionHistory";
import { ApiError } from "./api";
import { Badge, PageHeader, Panel, useRead, useWorkbench } from "./shared";
import { CommissionResources } from "./CommissionResources";
import { canReadRuns, useResearchRecord, type Binding } from "./useResearchRecord";
import { CommissionMaterials, useAttachmentIssue } from "./CommissionMaterials";
import { inputSizeIssue, probeUrlIssue, textIssues } from "./commissionSelection";
import {
  commissionRequest, editCommissionDraft, localCheckNeedsReview, useCommissionDraft,
  type CommissionDraft, type LocalCheckOption, type RedTeamMissionMode,
} from "./CommissionDraft";
import { CoverageNotice } from "./CommissionDelivery";
import { RedTeamReportPanel } from "./RedTeamReportPanel";
import {
  AgentModelFindings, ReportDownload, ReviewDraftDetails, ReviewOutcome, ReviewQuestions,
} from "./ResearchReviewReads";
import { researchStatus } from "./RuntimeStatus";
import { ResearchActivity } from "./ResearchActivity";
import { ResearchBlackboardPanel } from "./ResearchBlackboard";

type ID = string | number;
type ReadResult<T> = { data: T | null; error: string; loading: boolean; reload: () => void };
const decimal = /^[1-9]\d*$/;
const costPattern = /^\d{1,9}(\.\d{1,4})?$/;
const teamRoles = [
  { key: "docsLogic", label: "资料 Worker 配置", name: "资料 Worker" },
  { key: "sourceStatic", label: "源码 Worker 配置", name: "源码 Worker" },
  { key: "dynamicHttp", label: "动态 Worker 配置", name: "动态 Worker" },
] as const;
type Ceiling = { expected: number; actual: number; recognized: boolean; enforced: boolean };
type ManifestPin = {
  id: ID;
  version: ID;
  profile: string;
  result_profile: string;
  digest: string;
  provider?: string;
  model?: string;
  reasoning_mode?: string;
  capability?: string;
  prompt_profile_version?: number;
  blocker?: string;
};
type Presets = {
  contract_version: number;
  ready: boolean;
  can_include_originals?: boolean;
  local_check?: LocalCheckOption;
  blockers?: string[];
  manifests: ManifestPin[];
  definition?: { id: ID; version: ID; key?: string };
  tool?: {
    tool: string;
    version: string;
    deployment_sha256?: string;
    protocol_sha256?: string;
    granted: boolean;
    program: Binding;
    protocol_input: Binding;
  };
  database_ceilings: {
    message_runes: Ceiling;
    invocation_sources: Ceiling;
    fixed_sources: Ceiling;
    provider_request_bytes: Ceiling;
  };
  limits: {
    goal_runes: number;
    scope_runes: number;
    inputs: number;
    input_bytes?: number;
    max_model_calls: number;
    max_executions: number;
    wall_seconds: number;
  };
};
// Blocker codes are server contract identifiers. The page translates them so a
// missing provision reads as an instruction instead of a code.
const blockerText: Record<string, string> = {
  research_manifest_missing: "项目尚未发布 research-step 研究配置（Manifest），需要项目所有者先发布。",
  research_definition_missing: "项目缺少可用的研究工作流定义（单个 source.bind@2 步骤），需要项目所有者先创建。",
  research_tool_not_registered: "本机未注册 material-read 工具，无法读取材料。",
  research_tool_not_granted: "当前身份尚未获得 material-read 工具授权。",
  research_tool_artifacts_missing: "项目内缺少与本机工具匹配的固定构件（程序或协议），需要项目所有者上传。",
  model_grant_missing: "当前身份没有模型调用授权（model.invoke@1）。",
  capability_grant_missing: "当前身份没有研究所需能力的授权。",
  commission_cloud_unavailable: "当前没有匹配且可用的云端部署。请核对服务配置和访问凭据，并确认项目已发布对应版本。",
  deployment_changed: "服务配置已变更，原版本不可用。请核对并选择匹配的新版本。",
  database_capacity_below_source: "数据库实际容量限制低于当前源码常量，派发会被拒绝；需要先核对并迁移。",
  database_capacity_unverified: "数据库容量约束无法按规范形式读取，无法确认是否满足运行要求；派发会被拒绝。",
};

function modelLabel(m: ManifestPin) {
  const name = `${m.provider || "未标注供应商"} / ${m.model || "未标注模型"}`;
  if (m.blocker || !m.reasoning_mode) return name;
  if (m.reasoning_mode === "disabled") return name + " · 推理关闭";
  return name + " · 推理 " + (m.reasoning_mode === "max" ? "Max" : m.reasoning_mode);
}

function sourcePromptCompatible(m: ManifestPin) {
  return m.prompt_profile_version === undefined ||
    (m.prompt_profile_version >= 2 && m.prompt_profile_version <= 5) ||
    m.prompt_profile_version === 7;
}

function manifestOptionLabel(m: ManifestPin, forSource: boolean) {
  const prompt = m.prompt_profile_version ? ` · 提示 v${m.prompt_profile_version}` : "";
  const status = m.blocker
    ? (m.blocker === "deployment_changed" ? " · 部署已变更" : " · 不可用")
    : (forSource && !sourcePromptCompatible(m) ? " · 不兼容源码模式" : "");
  return `${modelLabel(m)} · v${m.version}${prompt} · #${m.id}${status}`;
}

const localCheckText: Record<string, string> = {
  local_check_unavailable: "本机校对的授权、程序或配置已变更。请撤下原选择，再核对当前可用选项。",
  local_check_no_compatible_input: "本机校对需要至少一项兼容资料。请按输入要求调整选择后重新勾选。",
  local_check_budget_insufficient: "启用本机校对至少需要 2 次模型调用和 1 次执行。",
};

function preventsOriginals(code: string) {
  return code === "capability_grant_missing" || code === "model_grant_missing" ||
    code === "research_tool_not_granted" || code === "research_manifest_missing";
}

function CeilingRow({ label, ceiling }: { label: string; ceiling: Ceiling }) {
  return (
    <tr>
      <th scope="row">{label}</th>
      <td>{ceiling.expected}</td>
      <td>{ceiling.recognized ? ceiling.actual : "无法识别"}</td>
      <td>{!ceiling.recognized ? "未确认" : ceiling.enforced ? "已强制" : "低于源码"}</td>
    </tr>
  );
}

function PresetsPanel({ presets }: { presets: ReadResult<Presets> }) {
  const data = presets.loading ? null : presets.data;
  return (
    <Panel title="当前项目可用的研究条件">
      {presets.loading && <p role="status">{presets.data ? "正在重新核对项目条件，已保留填写内容。" : "正在读取项目可用的研究条件…"}</p>}
      {presets.error && <div role="alert">
        <p>{presets.error}</p>
        <button type="button" onClick={presets.reload}>重新核对项目条件</button>
      </div>}
      {data && (
        <div className="stack">
          <p>
            <Badge>{data.ready ? "可发起" : "暂不可发起"}</Badge>{" "}
            {data.ready
              ? "提交时固定所选资料的版本和研究配置。"
              : "请先由项目所有者或运维人员补齐以下条件。"}
          </p>
          {!!data.blockers?.length && (
            <ul>
              {data.blockers.map((code) => (
                <li key={code}>
                  <code>{code}</code> · {blockerText[code] ?? "未登记的缺口代码"}
                </li>
              ))}
            </ul>
          )}
          <details className="commission-diagnostics">
            <summary>核对研究配置、工具授权和数据库限制</summary>
            <h3>已发布的研究配置</h3>
            {data.manifests.length === 0 ? (
              <p>项目内没有 research-step 配置。</p>
            ) : (
              <ul>
                {data.manifests.map((m) => (
                  <li key={String(m.id)}>
                    #{m.id} v{m.version} · {modelLabel(m)}
                    {m.prompt_profile_version ? ` · 提示 v${m.prompt_profile_version}` : ""}
                    {m.prompt_profile_version !== undefined && !sourcePromptCompatible(m) && "（仅普通材料）"}
                    {" "}· 能力 {m.capability || "未标注"} · <code>{m.digest}</code>
                    {m.blocker && <span> · {blockerText[m.blocker] ?? "当前配置不可用"}</span>}
                  </li>
                ))}
              </ul>
            )}
            <dl className="record-list">
              <dt>工作流定义</dt>
              <dd>
                {data.definition
                  ? `#${data.definition.id} v${data.definition.version}${data.definition.key ? ` · ${data.definition.key}` : ""}`
                  : "缺失"}
              </dd>
              <dt>读取工具</dt>
              <dd>
                {data.tool
                  ? `${data.tool.tool} ${data.tool.version} · ${data.tool.granted ? "已授权" : "未授权"} · 程序 #${
                      data.tool.program.id
                    } v${data.tool.program.version} · 协议 #${data.tool.protocol_input.id} v${
                      data.tool.protocol_input.version
                    }`
                  : "未注册"}
              </dd>
            </dl>
            <h3>数据库实际执行的容量限制</h3>
            <table>
              <thead>
                <tr>
                  <th scope="col">限制</th>
                  <th scope="col">源码常量</th>
                  <th scope="col">数据库实际</th>
                  <th scope="col">状态</th>
                </tr>
              </thead>
              <tbody>
                <CeilingRow label="单轮消息字符" ceiling={data.database_ceilings.message_runes} />
                <CeilingRow label="单次调用来源数" ceiling={data.database_ceilings.invocation_sources} />
                <CeilingRow label="固定来源数" ceiling={data.database_ceilings.fixed_sources} />
                <CeilingRow label="请求字节" ceiling={data.database_ceilings.provider_request_bytes} />
              </tbody>
            </table>
            <p>
              每次最多提交目标 {data.limits.goal_runes} 字符、授权范围 {data.limits.scope_runes} 字符、研究输入{" "}
              {data.limits.inputs} 项、模型调用 {data.limits.max_model_calls} 次、执行{" "}
              {data.limits.max_executions} 次、时长 {data.limits.wall_seconds} 秒。
            </p>
          </details>
        </div>
      )}
    </Panel>
  );
}

function CommissionForm({ presets, refreshing, refreshPresets }: {
  presets: Presets; refreshing: boolean; refreshPresets: () => void;
}) {
  const { api, project, navigate, role } = useWorkbench();
  const { draft: saved, save } = useCommissionDraft();
  const draft: CommissionDraft = saved ?? {
    goal: "", scope: "", objectMode: "materials", workerManifest: "", teamMode: false, probeUrl: "",
    selection: [], includeOriginals: false,
    manifest: presets.manifests[0] && !presets.manifests[0].blocker ? String(presets.manifests[0].id) : "",
    costBudget: "", calls: "4", executions: "2", wall: "300",
    busy: false, unconfirmed: "", error: "",
  };
  const { goal, scope, selection, includeOriginals, manifest, costBudget, calls, executions,
    wall, busy, unconfirmed, localCheck, error } = draft;
  const objectMode = draft.objectMode ?? "materials";
  const sourceArchive = objectMode === "source_archive";
  const workerManifest = draft.workerManifest ?? "";
  const teamMode = sourceArchive && Boolean(draft.teamMode);
  const parallelMode = teamMode && Boolean(draft.parallelMode);
  const maxConcurrent = draft.maxConcurrent ?? "4";
  const missionMode: RedTeamMissionMode = draft.missionMode ?? "";
  const requireVerifier = Boolean(draft.requireVerifier);
  const probeUrl = draft.probeUrl ?? "";
  const teamWorkers = draft.teamWorkers ??
    { docsLogic: workerManifest, sourceStatic: workerManifest, dynamicHttp: workerManifest };
  const edit = (patch: Partial<CommissionDraft>) => save(editCommissionDraft(draft, patch));
  const sending = useRef("");
  const canWrite = canReadRuns(role);
  useEffect(() => () => { sending.current = ""; }, []);

  const goalRunes = Array.from(goal.trim()).length;
  const scopeRunes = Array.from(scope.trim()).length;
  const inputs = selection.length;
  const { limits } = presets;
  const sizeIssue = inputSizeIssue(selection, limits.input_bytes);
  const attachmentIssue = useAttachmentIssue(selection, canWrite && inputs <= limits.inputs && !sizeIssue && !unconfirmed);
  const selected = presets.manifests.find((m) => String(m.id) === manifest);
  const selectedWorker = presets.manifests.find((m) => String(m.id) === workerManifest);
  const workerOptions = presets.manifests.filter((m) => String(m.id) !== manifest);
  const configuration = JSON.stringify([
    manifest, String(selected?.version ?? ""), selected?.digest, Boolean(selected?.blocker),
    String(presets.definition?.id ?? ""), String(presets.definition?.version ?? ""),
  ]);
  const localCheckOption = presets.local_check;
  const checkNeedsReview = !sourceArchive && localCheckNeedsReview(draft, localCheckOption, configuration);

  function validationError() {
    if (checkNeedsReview) return localCheckText.local_check_unavailable;
    if (includeOriginals && !sourceArchive && !presets.can_include_originals) return "当前配置不支持随附原文。请取消随附或更换配置。";
    if (sizeIssue || attachmentIssue) return sizeIssue || attachmentIssue;
    if (!goalRunes || !scopeRunes) return "请填写研究目标和授权范围。";
    if (goalRunes > limits.goal_runes || scopeRunes > limits.scope_runes) return "研究目标或授权范围超过字数上限。";
    if (sourceArchive) {
      if (selection.length !== 1 || selection[0].kind !== "source_archive") {
        return "源码快照模式需要选择一个 ZIP 附件作为研究对象。";
      }
      if (!selected || selected.blocker) return "请选择可用的主研究配置。";
      if (!sourcePromptCompatible(selected)) return textIssues.question_source_prompt_incompatible;
      if (teamMode) {
        for (const role of teamRoles) {
          const value = teamWorkers[role.key];
          const candidate = presets.manifests.find((m) => String(m.id) === value);
          if (!value || !candidate || candidate.blocker) {
            return "请为" + role.name + "选择可用的研究配置。";
          }
          if (!sourcePromptCompatible(candidate)) return textIssues.question_source_prompt_incompatible;
          if (value === manifest) return "Worker 研究配置需要与主研究配置不同。";
        }
        const probeIssue = probeUrlIssue(probeUrl);
        if (probeIssue) return probeIssue;
      } else {
        if (!workerManifest || !selectedWorker || selectedWorker.blocker) {
          return "请选择可用的源码 Worker 研究配置。";
        }
        if (!sourcePromptCompatible(selectedWorker)) return textIssues.question_source_prompt_incompatible;
        if (workerManifest === manifest) return "Worker 研究配置需要与主研究配置不同。";
      }
    } else {
      if (!inputs) return "请至少选择一份允许读取的资料。";
    }
    if (inputs > limits.inputs) return "资料数量超过上限。";
    if (costBudget !== "" && !costPattern.test(costBudget)) {
      return "金额请填写非负十进制数，整数部分最多 9 位，小数部分最多 4 位。";
    }
    if (!decimal.test(wall) || Number(wall) < 20 || Number(wall) > limits.wall_seconds) {
      return `运行时间需为 20 到 ${limits.wall_seconds} 秒之间的整数。`;
    }
    const defaultCalls = !sourceArchive && localCheck && calls === "";
    const defaultExecutions = !sourceArchive && localCheck && executions === "";
    if ((!defaultCalls && (!decimal.test(calls) || Number(calls) > limits.max_model_calls)) ||
        (!defaultExecutions && (!decimal.test(executions) || Number(executions) > limits.max_executions))) {
      return "请在标明的范围内填写正整数次数。";
    }
    if (sourceArchive && Number(calls) < 3) return "源码研究至少需要 3 次模型调用和 1 次执行。";
    if (teamMode && (Number(calls) < 8 || Number(executions) < 2)) {
      return "三人协作团队至少需要 8 次模型调用和 2 次执行。";
    }
    if (localCheck && !defaultCalls && Number(calls) < 2) return localCheckText.local_check_budget_insufficient;
    return "";
  }
  const issue = validationError();
  const cannotAttachOriginals = !presets.can_include_originals || !selected || Boolean(selected.blocker) ||
    Boolean(presets.blockers?.some(preventsOriginals));
  useEffect(() => {
    // Keep the old choice visible until the user removes it. A retry uses its original payload.
    if (!saved || saved.busy || saved.unconfirmed || refreshing) return;
    const dropOriginals = saved.includeOriginals && cannotAttachOriginals;
    const revokedCheck = saved.localCheck && !saved.localCheck.invalidated && checkNeedsReview;
    if (!dropOriginals && !revokedCheck) return;
    save({
      ...saved,
      includeOriginals: dropOriginals ? false : saved.includeOriginals,
      localCheck: revokedCheck && saved.localCheck ? { ...saved.localCheck, invalidated: true } : saved.localCheck,
    });
  }, [saved, save, refreshing, cannotAttachOriginals, checkNeedsReview]);
  const canSubmit = canWrite && !busy && (unconfirmed !== "" ||
    (!refreshing && presets.ready && selected && !selected.blocker && !issue));

  function changeObjectMode(next: "materials" | "source_archive") {
    if (next === objectMode) return;
    const isSource = next === "source_archive";
    const usable = (m: ManifestPin) => !m.blocker && (!isSource || sourcePromptCompatible(m));
    const currentMainUsable = Boolean(selected && usable(selected));
    const nextMain = isSource && !currentMainUsable
      ? String(presets.manifests.find(usable)?.id ?? manifest)
      : manifest;
    const workerAvailable = presets.manifests.some((m) => String(m.id) === workerManifest && usable(m));
    const candidate = presets.manifests.find((m) => String(m.id) !== nextMain && usable(m));
    edit({
      objectMode: next, manifest: nextMain, selection: [], includeOriginals: false, localCheck: undefined,
      teamMode: false, probeUrl: "", teamWorkers: undefined,
      workerManifest: isSource
        ? (workerAvailable && workerManifest !== nextMain ? workerManifest : (candidate ? String(candidate.id) : ""))
        : "",
    });
  }

  function changeTeamMode(enabled: boolean) {
    if (!enabled) {
      edit({ teamMode: false, probeUrl: "" });
      return;
    }
    const patch: Partial<CommissionDraft> = { teamMode: true, teamWorkers };
    if (!decimal.test(calls) || Number(calls) < 8) {
      patch.calls = String(Math.min(16, limits.max_model_calls));
    }
    if (!decimal.test(executions) || Number(executions) < 2) {
      patch.executions = String(Math.min(6, limits.max_executions));
    }
    edit(patch);
  }

  function changeTeamWorker(key: typeof teamRoles[number]["key"], value: string) {
    edit({ teamWorkers: { ...teamWorkers, [key]: value } });
  }

  function changeManifest(id: string) {
    const usable = (m: ManifestPin) => !m.blocker && (!sourceArchive || sourcePromptCompatible(m));
    const workerAvailable = presets.manifests.some((m) => String(m.id) === workerManifest && usable(m));
    const candidate = presets.manifests.find((m) => String(m.id) !== id && usable(m));
    const teamPatch = draft.teamWorkers
      ? {
        teamWorkers: Object.fromEntries(teamRoles.map((role) => {
          const value = draft.teamWorkers?.[role.key] ?? "";
          const chosen = presets.manifests.find((m) => String(m.id) === value && usable(m));
          return [role.key, chosen && value !== id ? value : (candidate ? String(candidate.id) : "")];
        })) as typeof draft.teamWorkers,
      }
      : {};
    edit({
      manifest: id, includeOriginals: false,
      ...(sourceArchive && (workerManifest === id || !workerAvailable)
        ? { workerManifest: candidate ? String(candidate.id) : "" } : {}),
      ...teamPatch,
    });
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!canSubmit || sending.current) return;
    // A lost response can follow a committed creation. Keep the draft frozen
    // until the user retries the same key or explicitly starts a new request.
    const key = unconfirmed || "commission-" + crypto.getRandomValues(new Uint32Array(4)).join("-");
    sending.current = key;
    edit({ busy: true });
    try {
      const created = await api.post<{ run: { id: ID } }>(
        `/projects/${project}/research-commissions`, commissionRequest(draft, key),
      );
      if (!decimal.test(String(created?.run?.id))) throw new Error("未收到运行编号");
      // The scope may still exist after leaving the form. Release the draft
      // there without redirecting the user away from their current page.
      save(null);
      if (sending.current === key) navigate("research-commission", { run: String(created.run.id) });
    } catch (err) {
      const reason = err instanceof ApiError ? err.reason ?? "" : "";
      const checkError = localCheckText[reason];
      if (!(err instanceof ApiError) || err.status >= 500 || err.status === 408) {
        edit({
          busy: false, unconfirmed: key,
          error: "未能确认提交结果。请刷新下方历史委托，或用原请求重试。" + (checkError ?? ""),
        });
      } else {
        const blocker = blockerText[reason];
        edit({
          busy: false, error: checkError ?? textIssues[reason] ?? blocker ?? err.message,
          ...(!unconfirmed && preventsOriginals(reason) ? { includeOriginals: false } : {}),
          ...(!unconfirmed && localCheck && reason === "local_check_unavailable"
            ? { localCheck: { ...localCheck, invalidated: true } } : {}),
        });
        if (blocker || reason === "local_check_unavailable") refreshPresets();
      }
    } finally {
      sending.current = "";
    }
  }

  return (
    <Panel title="新建研究委托">
      {!canWrite && <p role="alert">当前身份不是编辑者，不能发起研究委托。</p>}
      <p>
        <strong>项目内共享</strong>　研究目标和授权范围会保存为项目材料，拥有材料查看权限的成员可读。
        本页的委托历史按发起人显示。请勿填写密钥或不宜共享的信息。
      </p>
      {saved && <div className="toolbar">
        <small>草稿仅在本项目内切页时保留。刷新、切换项目或身份、退出后会清空。</small>
        {!unconfirmed && !busy && <button className="btn" type="button" onClick={() => save(null)}>清空草稿</button>}
      </div>}
      <form className="stack" onSubmit={submit}>
        <fieldset className="stack commission-draft" disabled={busy || Boolean(unconfirmed)}>
          <label>
            研究对象与目标
            <textarea
              required
              rows={3}
              value={goal}
              onChange={(e) => edit({ goal: e.target.value })}
              placeholder="说明研究对象与要回答的问题。"
            />
          </label>
          <small>
            {goalRunes} / {presets.limits.goal_runes} 字符
          </small>
          <label>
            授权范围
            <textarea
              required
              rows={3}
              value={scope}
              onChange={(e) => edit({ scope: e.target.value, includeOriginals: false })}
              placeholder="说明允许的操作边界与禁止事项。"
            />
          </label>
          <small>
            {scopeRunes} / {presets.limits.scope_runes} 字符。{sourceArchive
              ? "授权应覆盖对所选源码快照的只读查询；模型不执行目标代码，不访问快照以外的文件。"
              : localCheck
                ? "授权应覆盖所选原文，以及适用资料的本机处理。"
                : "系统只允许读取下方选定的原文。"}
            这里填写的要求由模型理解，系统不会逐条执行文字限制。请勿选择不允许模型查看的内容。
          </small>

          <fieldset className="commission-send">
            <legend>研究对象</legend>
            <label className="commission-tick">
              <input type="radio" name="commission-object-mode" checked={!sourceArchive} disabled={busy}
                onChange={() => changeObjectMode("materials")} />
              <span>材料正文或附件</span>
            </label>
            <label className="commission-tick">
              <input type="radio" name="commission-object-mode" checked={sourceArchive} disabled={busy}
                onChange={() => changeObjectMode("source_archive")} />
              <span>完整源码快照（ZIP 附件）</span>
            </label>
            <small>
              {sourceArchive
                ? "只读源码模式：模型按需列出、搜索和读取 ZIP 中的文件；整包不会随首轮发送。"
                : "按需读取所选正文或附件；适合材料已明确选定的普通文档委托。"}
            </small>
          </fieldset>

          <CommissionMaterials
            selection={selection}
            onChange={(items) => edit({ selection: items, includeOriginals: false })}
            limit={sourceArchive ? 1 : presets.limits.inputs}
            byteLimit={presets.limits.input_bytes}
            disabled={busy || !canWrite}
            sourceArchive={sourceArchive}
          />

          <label>
            {sourceArchive ? "主研究（协调者）配置" : "模型与研究配置"}
            <select value={manifest} onChange={(e) => changeManifest(e.target.value)}>
              {!selected && <option disabled value={manifest}>{manifest ? "原配置已不在可选列表中" : "请选择可用配置"}</option>}
              {presets.manifests.map((m) => (
                <option key={String(m.id)} value={String(m.id)} disabled={Boolean(m.blocker) || (sourceArchive && !sourcePromptCompatible(m))}>
                  {manifestOptionLabel(m, sourceArchive)}
                </option>
              ))}
            </select>
          </label>
          {!unconfirmed && presets.ready && (!selected || selected.blocker) && (
            <p role="status">请选择已获授权的配置。系统不会自动换用其他模型。</p>
          )}

          {sourceArchive && (
            <>
              {!teamMode && (
                <label>
                  源码 Worker 配置
                  <select value={workerManifest} onChange={(e) => edit({ workerManifest: e.target.value })}>
                    {!selectedWorker && <option disabled value={workerManifest}>
                      {workerManifest ? "原 Worker 配置已不在可选列表中" : "请选择 Worker 配置"}
                    </option>}
                    {workerOptions.map((m) => (
                      <option key={String(m.id)} value={String(m.id)} disabled={Boolean(m.blocker) || !sourcePromptCompatible(m)}>
                        {manifestOptionLabel(m, true)}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              {teamMode && (
                <fieldset className="commission-send">
                  <legend>三个角色各自使用的研究配置</legend>
                  {teamRoles.map((role) => {
                    const value = teamWorkers[role.key];
                    const chosen = presets.manifests.find((m) => String(m.id) === value);
                    return (
                      <label key={role.key}>
                        {role.label}
                        <select value={value} onChange={(e) => changeTeamWorker(role.key, e.target.value)}>
                          {!chosen && <option disabled value={value}>
                            {value ? "原 Worker 配置已不在可选列表中" : "请选择 Worker 配置"}
                          </option>}
                          {workerOptions.map((m) => (
                            <option key={String(m.id)} value={String(m.id)} disabled={Boolean(m.blocker) || !sourcePromptCompatible(m)}>
                              {manifestOptionLabel(m, true)}
                            </option>
                          ))}
                        </select>
                      </label>
                    );
                  })}
                </fieldset>
              )}
              {workerOptions.length === 0 && (
                <p role="status">源码研究需要两项不同的 research-step 配置：主研究配置和 Worker 配置。请项目所有者再发布一项。</p>
              )}
              <small>
                {teamMode
                  ? "三个角色可各自选择 Worker 研究配置，也可重复使用同一配置；每个角色都要与主研究配置不同。它们各自只看到本题分配的控制子集和任务，共用本次授权、查询与预算。"
                  : "主研究配置负责形成问题和最终判断；Worker 在同一授权、同一个源码查询工具下执行委派任务。主配置和 Worker 配置必须不同。"}
                所需配置都需要使用兼容当前问题契约（2–5 版或 7 版）的研究提示；列表中已标明各配置的提示版本与源码模式兼容性。
              </small>

              <div className="commission-send">
                <label className="commission-tick">
                  <input type="checkbox" checked={teamMode} disabled={busy}
                    onChange={(event) => changeTeamMode(event.target.checked)} />
                  <span>组建三人协作团队（资料、源码、动态 HTTP）</span>
                </label>
                <small>
                  主 Agent 只保留协调和判断，由三名 Worker 分别读取资料、检查源码机制和执行一次授权 GET 探测。
                  可使用上面为每个角色选择的研究配置。
                </small>
                {teamMode && (
                  <>
                    <label>
                      动态验证目标（HTTP GET URL）
                      <input
                        type="url"
                        required
                        placeholder="http://127.0.0.1:8080/status"
                        value={probeUrl}
                        onChange={(event) => edit({ probeUrl: event.target.value })}
                      />
                    </label>
                    <small>
                      只执行固定 GET，不跟随重定向，不自行选择主机。URL 必须在你填写的授权范围内；
                      部署和项目需要已注册、匹配并授权 http-probe 工具，否则提交时会说明缺口。
                    </small>
                    <fieldset className="commission-send">
                      <legend>红队任务模式与两层并发编排（可选）</legend>
                      <label>
                        任务模式（Mission Profile）
                        <select
                          value={missionMode}
                          onChange={(e) => edit({ missionMode: e.target.value as RedTeamMissionMode })}
                        >
                          <option value="">默认（不指定任务模式）</option>
                          <option value="vuln_research">漏洞深度研究 (vuln_research)</option>
                          <option value="specialized_audit">安全专项审计 (specialized_audit)</option>
                          <option value="comprehensive_redteam">综合红队评估 (comprehensive_redteam)</option>
                        </select>
                      </label>
                      {missionMode !== "" && (
                        <>
                          <label className="commission-tick">
                            <input
                              type="checkbox"
                              checked={requireVerifier}
                              onChange={(e) => edit({ requireVerifier: e.target.checked })}
                            />
                            <span>启用独立对抗复核员（require_verifier）</span>
                          </label>
                          <label>
                            独立复核员配置（independent_verifier，可选）
                            <select
                              value={teamWorkers.verifier ?? ""}
                              onChange={(e) => edit({ teamWorkers: { ...teamWorkers, verifier: e.target.value } })}
                            >
                              <option value="">沿用默认 Worker 配置</option>
                              {workerOptions.map((m) => (
                                <option key={String(m.id)} value={String(m.id)} disabled={Boolean(m.blocker) || !sourcePromptCompatible(m)}>
                                  {manifestOptionLabel(m, true)}
                                </option>
                              ))}
                            </select>
                          </label>
                        </>
                      )}
                      <label className="commission-tick">
                        <input
                          type="checkbox"
                          checked={parallelMode}
                          onChange={(e) => edit({ parallelMode: e.target.checked })}
                        />
                        <span>启用两层并发 Map-Reduce（parallel-delegation@1）</span>
                      </label>
                      {parallelMode && (
                        <>
                          <label>
                            最大并发槽数（1–4）
                            <select
                              value={maxConcurrent}
                              onChange={(e) => edit({ maxConcurrent: e.target.value })}
                            >
                              <option value="2">2</option>
                              <option value="3">3</option>
                              <option value="4">4（推荐）</option>
                            </select>
                          </label>
                          <label>
                            静态微专家配置（static_micro，可选）
                            <select
                              value={teamWorkers.staticMicro ?? ""}
                              onChange={(e) => edit({ teamWorkers: { ...teamWorkers, staticMicro: e.target.value } })}
                            >
                              <option value="">沿用源码 Worker 配置</option>
                              {workerOptions.map((m) => (
                                <option key={String(m.id)} value={String(m.id)} disabled={Boolean(m.blocker) || !sourcePromptCompatible(m)}>
                                  {manifestOptionLabel(m, true)}
                                </option>
                              ))}
                            </select>
                          </label>
                          <label>
                            动态微专家配置（dynamic_micro，可选）
                            <select
                              value={teamWorkers.dynamicMicro ?? ""}
                              onChange={(e) => edit({ teamWorkers: { ...teamWorkers, dynamicMicro: e.target.value } })}
                            >
                              <option value="">沿用动态 Worker 配置</option>
                              {workerOptions.map((m) => (
                                <option key={String(m.id)} value={String(m.id)} disabled={Boolean(m.blocker) || !sourcePromptCompatible(m)}>
                                  {manifestOptionLabel(m, true)}
                                </option>
                              ))}
                            </select>
                          </label>
                        </>
                      )}
                    </fieldset>
                  </>
                )}
              </div>
            </>
          )}

          {!sourceArchive && (presets.can_include_originals || includeOriginals) && inputs > 0 && (
            <div className="commission-send">
              <label className="commission-tick">
                <input type="checkbox" checked={includeOriginals} disabled={cannotAttachOriginals}
                  onChange={(event) => edit({ includeOriginals: event.target.checked })} />
                <span>把已选的 {inputs} 项原文随首轮请求发送给所选模型</span>
              </label>
              <small>
                默认由模型按需选读。勾选后会一次发送全部选定版本，共 {selection.reduce((total, item) => total + item.bytes, 0)} 字节，
                适合需要交叉核对的短资料。请确认授权允许。更换资料、模型或授权范围后需重新勾选。
              </small>
            </div>
          )}

          {!sourceArchive && canWrite && (localCheck || localCheckOption) && (
            <div className="commission-send">
              <label className="commission-tick">
                <input type="checkbox" checked={Boolean(localCheck)}
                  disabled={!localCheck && (refreshing || !presets.ready || !selected || Boolean(selected.blocker) || !inputs)}
                  onChange={(event) => {
                    if (!event.target.checked) {
                      edit({ localCheck: undefined });
                    } else if (localCheckOption) {
                      const { ref, label, program_sha256 } = localCheckOption;
                      edit({ localCheck: { ref, label, program_sha256, configuration } });
                    }
                  }} />
                <span>允许本机数据校对 · {localCheck?.label ?? localCheckOption?.label}</span>
              </label>
              <small>
                {checkNeedsReview ? "原选择需要重新核对。" : <>
                  {localCheckOption?.input_hint}{" "}
                  单独读取和本机校对各占一次执行额度。校对成功可同时核对原文和输出。
                  此选项沿用已有权限，是否执行取决于本次委托。若模型答复格式有误，系统可在总调用额度内要求一次更正。
                </>}
              </small>
            </div>
          )}

          <fieldset className="commission-budget-form">
            <legend>预算</legend>
            <label>
              总费用额度（仅记录）
              <input
                inputMode="decimal"
                placeholder="例如 5.00"
                value={costBudget}
                onChange={(e) => edit({ costBudget: e.target.value })}
              />
            </label>
            <small>
              平台仅强制时间和次数上限。费用额度只作记录，达到金额不会自动停止。
              {localCheck && "调用和执行次数留空时采用服务端默认值。"}
            </small>
            <label>
              运行时间上限（20 到 {limits.wall_seconds} 秒）
              <input
                required
                inputMode="numeric"
                pattern="[1-9][0-9]*"
                value={wall}
                onChange={(e) => edit({ wall: e.target.value })}
              />
            </label>
            <label>
              执行次数上限（1 到 {presets.limits.max_executions}）
              <input
                required={!localCheck}
                inputMode="numeric"
                pattern="[1-9][0-9]*"
                value={executions}
                onChange={(e) => edit({ executions: e.target.value })}
              />
            </label>
            <label>
              模型调用次数上限（{sourceArchive ? 3 : localCheck ? 2 : 1} 到 {presets.limits.max_model_calls}）
              <input
                required={sourceArchive || !localCheck}
                inputMode="numeric"
                pattern="[1-9][0-9]*"
                value={calls}
                onChange={(e) => edit({ calls: e.target.value })}
              />
            </label>
          </fieldset>

        </fieldset>
        {issue && (inputs > 0 || goalRunes > 0) && <p role="status">{issue}</p>}
        {sourceArchive ? (
          <div className="commission-notice" role="status">
            <strong>{teamMode ? "完整源码快照 · 三人协作团队模式。" : "完整源码快照模式。"}</strong>
            <p>
              {teamMode
                ? "主 Agent 委派三个 Worker：资料与逻辑、源码静态机制、动态 HTTP 探测。前两者通过只读 material-read 查询同一份快照，动态角色只执行已固定的 GET。三者共用授权、预算和当前任务黑板；整包不会随首轮发送。"
                : "模型通过只读 material-read 每次列出、搜索或读取指定位置，整包不会随首轮发送。主研究配置可以委派源码 Worker；二者共用本次授权和查询工具。目标是源码证据，不执行目标代码。"}
            </p>
          </div>
        ) : includeOriginals ? (
          <div className="commission-notice" role="status">
            <strong>已选择首轮发送全部选定原文。</strong>
            <p>发送原文会占用模型输入容量。若无法完整发送，系统会停止。无需逐项执行读取工具，其他限制仍然生效。</p>
          </div>
        ) : !localCheck && <CoverageNotice inputs={inputs} calls={calls} executions={executions} />}
        {error && <p role="alert">{error}</p>}
        {unconfirmed && <p>
          之前的委托可能已建立，请先在历史委托中核对。重试会复用原请求和全部选项。
          放弃重试不会取消原委托。按新委托提交可能重复运行并产生额外用量。
          {(includeOriginals || localCheck) && "重新提交前请再次确认所选资料及授权选项。"}
        </p>}
        <button className="primary" disabled={!canSubmit}>
          {busy ? "正在提交…" : unconfirmed ? "用原请求重试" : "发起研究委托"}
        </button>
        {unconfirmed && (
          <button type="button" disabled={busy} onClick={() => edit({ unconfirmed: "", includeOriginals: false })}>
            放弃重试，按新委托编辑
          </button>
        )}
      </form>
    </Panel>
  );
}

function CommissionDetail({ runID }: { runID: string }) {
  const { api, navigate } = useWorkbench();
  const { base, detail, brief, run, snapshot, pending, allowed: canWrite } = useResearchRecord(runID);
  const [control, setControl] = useState({ busy: false, error: "", note: "" });
  const reloadDetail = detail.reload;
  const reloadBrief = brief.reload;
  async function cancel() {
    if (!run || !base) return;
    setControl({ busy: true, error: "", note: "" });
    try {
      await api.post(`${base}/cancel`, { revision: BigInt(run.revision) });
      setControl({ busy: false, error: "", note: "已请求终止，等待服务端更新状态。" });
      detail.reload();
      brief.reload();
    } catch (err) {
      const reason = err instanceof Error ? err.message : "终止请求失败";
      setControl({ busy: false, error: "尚未确认终止，请核对刷新后的运行状态。" + reason, note: "" });
      reloadDetail();
      reloadBrief();
    }
  }

  if (!base) return <p role="alert">运行编号无效。</p>;
  if (!canWrite) return <p role="alert">需要项目编辑权限才能查看自己的委托。</p>;
  return (
    <div className="stack">
      <Panel title="总览" action={snapshot && !detail.loading && !brief.loading ? <ReportDownload brief={snapshot} /> : undefined}>
        {detail.loading && <p role="status">正在读取研究运行…</p>}
        {detail.error && <div role="alert">
          <p>{detail.error}</p>
          {!detail.loading && canWrite && (
            <button type="button" onClick={() => { reloadDetail(); reloadBrief(); }}>重新读取委托</button>
          )}
        </div>}
        {run && (
          <div className="stack">
            <h3 className="document-summary">{run.goal_label}</h3>
            <p>
              <Badge>{snapshot?.delivery?.progress ?? researchStatus(run.state, run.reason)}</Badge>
              {" "}· 委托 #{run.id} · 修订 {run.revision}
            </p>
            {brief.loading && !snapshot && <p role="status">正在核对本次记录…</p>}
            {brief.error && <p role="alert">报告读取失败 · {brief.error}</p>}
            {!snapshot && !brief.loading && (brief.data || brief.error) && (
              <p role="status">
                暂无与当前运行版本一致的报告。
                <button type="button" onClick={() => { detail.reload(); brief.reload(); }}>
                  重新核对
                </button>
              </p>
            )}
            {pending && (
              <section className="commission-control" aria-label="管理">
                <h3>管理</h3>
                <div className="toolbar">
                  <button
                    type="button"
                    disabled={!canWrite || run.state === "cancelling" || control.busy || Boolean(control.note)}
                    onClick={cancel}
                  >
                    {control.busy ? "正在请求终止…" : "终止本次委托"}
                  </button>
                  <button type="button" disabled>
                    暂停（未实现）
                  </button>
                  <button type="button" disabled>
                    追加资料（未实现）
                  </button>
                </div>
                <small>
                  终止请求受理后停止接纳新操作，已在途工作仍需收尾。终态以服务端记录为准。
                </small>
                {control.note && <p role="status">{control.note}</p>}
                {control.error && <p role="alert">{control.error}</p>}
              </section>
            )}
            {pending && <CommissionResources run={run} />}
            {snapshot && <ReviewOutcome brief={snapshot} />}
            {!pending && <CommissionResources run={run} />}
            {!pending && <div className="toolbar">
              <strong>管理</strong>
              <button type="button" disabled>终止本次委托</button>
              <small>本次运行已停止。暂停和追加资料尚未实现。</small>
            </div>}
            <p className="muted">整项委托的签收状态未在此核验。单项发现的正式复核与签收请查看具名记录。</p>
            <details>
              <summary>配置、目标版本与运行快照</summary>
              {run.reason && <p>运行原因代码 · <code>{run.reason}</code></p>}
              {run.deadline && <p>截止时间 · {run.deadline}</p>}
              <dl className="record-list">
                {run.plan.goal_id != null && (
                  <>
                    <dt>固定目标</dt>
                    <dd>
                      #{run.plan.goal_id} v{run.plan.goal_version}
                    </dd>
                  </>
                )}
                {run.plan.manifest_id != null && (
                  <>
                    <dt>固定 Manifest</dt>
                    <dd>
                      #{run.plan.manifest_id} v{run.plan.manifest_version}
                    </dd>
                  </>
                )}
                {run.plan.definition_id != null && (
                  <>
                    <dt>固定工作流定义</dt>
                    <dd>
                      #{run.plan.definition_id} v{run.plan.definition_version}
                    </dd>
                  </>
                )}
                {run.plan.initial_snapshot_id != null && (
                  <>
                    <dt>初始固定来源快照</dt>
                    <dd>#{run.plan.initial_snapshot_id}</dd>
                  </>
                )}
                {run.current_snapshot_id != null && (
                  <>
                    <dt>当前快照</dt>
                    <dd>#{run.current_snapshot_id}</dd>
                  </>
                )}
              </dl>
            </details>
            {!!run.plan.tools?.some((tool) => tool.material_query) && (
              <section>
                <h3>本次提交的源码对象</h3>
                <ul>
                  {run.plan.tools.flatMap((tool) => tool.material_query ? [tool] : []).map((tool) => (
                    <li key={tool.control}>
                      {tool.control} · ZIP 制品 #{tool.material_query!.archive.id} v{tool.material_query!.archive.version} ·{" "}
                      <code>{tool.material_query!.archive.sha256}</code>
                    </li>
                  ))}
                </ul>
                {!!run.plan.specialists?.length && (
                  <p>
                    已固定源码 Worker 配置：{" "}
                    {run.plan.specialists.map((item) => item.name + " #" + item.manifest_id +
                      " v" + item.manifest_version).join("、")}
                  </p>
                )}
                <small>整包不会随委托自动发送；模型通过只读 material-read 按需列出、搜索和读取。</small>
              </section>
            )}
            {!snapshot?.delivery && !!run.plan.corpus?.length && (
              <section>
                <h3>本次提交的研究输入</h3>
                <p>下列为提交清单，读取与引用情况尚未核对。</p>
                <ul>
                  {run.plan.corpus.map((entry) => (
                    <li key={entry.name}>
                      {entry.name} · 制品 #{entry.artifact.id} v{entry.artifact.version} ·{" "}
                      <code>{entry.artifact.sha256}</code>
                    </li>
                  ))}
                </ul>
              </section>
            )}
            <div className="toolbar">
              <button type="button" onClick={() => navigate("research-commission")}>
                新建研究委托
              </button>
              <button
                type="button"
                onClick={() => navigate("research-workbench", { researchRun: String(run.id) })}
              >
                打开研究运行工作台
              </button>
            </div>
          </div>
        )}
      </Panel>

      <ResearchBlackboardPanel runID={runID} />

      <RedTeamReportPanel runID={runID} />

      <Panel title="研究认识">
        {snapshot && (
          <div className="stack">
            {snapshot.draft ? <ReviewDraftDetails draft={snapshot.draft} runID={snapshot.run.id} showSummary={!snapshot.delivery} foldSources={Boolean(snapshot.delivery)} /> : (
              <>
                <p>暂无收尾草稿。下方保留本次运行已保存的问题、候选成果和操作记录。</p>
                <ReviewQuestions questions={snapshot.delivery?.stage_questions ?? []} />
              </>
            )}
          </div>
        )}
      </Panel>

      <Panel title="成果">
        {snapshot && (
          <div className="stack">
            {snapshot.model_findings?.length ? (
              <AgentModelFindings findings={snapshot.model_findings} />
            ) : (
              <p>当前未登记候选发现。仅凭这一点无法判断目标是否完成，或是否存在问题。</p>
            )}
            {snapshot.report_markdown && (
              <details>
                <summary>查看本次记录原文 · Markdown</summary>
                <pre className="research-body" tabIndex={0}>{snapshot.report_markdown}</pre>
              </details>
            )}
            <div className="toolbar">
              <button type="button" onClick={() => navigate("findings")}>打开发现与证据</button>
              <button type="button" onClick={() => navigate("reviews")}>打开独立复核</button>
            </div>
          </div>
        )}
      </Panel>

      <Panel title="过程">
        {run && <ResearchActivity surface="research-commission" run={run} delivery={snapshot?.delivery} />}
      </Panel>
    </div>
  );
}

export default function ResearchCommission() {
  const { project, params, navigate, role } = useWorkbench();
  const runID = params.get("run") ?? "";
  const historyOnly = !runID && params.get("history") === "1";
  const presets = useRead<Presets>(
    runID || historyOnly ? null : `/projects/${project}/research-commissions/presets`,
    "project",
  );
  return (
    <main className="research-page commission-page">
      <PageHeader
        title={historyOnly ? "我的研究记录" : "研究委托"}
        subtitle={historyOnly ? "按提交顺序查找本项目中的委托、已有答复和停止记录。" :
          "写明目标并选择资料，查看研究进展、答复依据和停止原因。"}
        action={
          <div className="toolbar">
            {canReadRuns(role) && (historyOnly || Boolean(runID)) && (historyOnly
              ? <button type="button" className="primary" onClick={() => navigate("research-commission")}>新建研究委托</button>
              : <button type="button" onClick={() => navigate("research-commission", { history: "1" })}>全部研究记录</button>)}
            <button type="button" onClick={() => navigate("research-workbench", decimal.test(runID) ? { researchRun: runID } : {})}>
              研究运行工作台
            </button>
            <button type="button" onClick={() => navigate("materials")}>
              材料与制品
            </button>
          </div>
        }
      />
      {runID ? (
        <CommissionDetail key={project + "/" + runID} runID={runID} />
      ) : (
        <div className="stack">
          {!historyOnly && <PresetsPanel presets={presets} />}
          {!historyOnly && presets.data && <CommissionForm presets={presets.data}
            refreshing={presets.loading} refreshPresets={presets.reload} />}
          <CommissionHistory />
        </div>
      )}
    </main>
  );
}
