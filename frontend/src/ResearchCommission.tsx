import { useEffect, useRef, useState, type FormEvent } from "react";
import { CommissionHistory } from "./CommissionHistory";
import { ApiError } from "./api";
import { Badge, PageHeader, Panel, useRead, useWorkbench } from "./shared";
import { CommissionResources } from "./CommissionResources";
import { canReadRuns, useResearchRecord, type Binding } from "./useResearchRecord";
import { CommissionMaterials, useAttachmentIssue } from "./CommissionMaterials";
import { inputSizeIssue, textIssues } from "./commissionSelection";
import {
  commissionRequest, editCommissionDraft, localCheckNeedsReview, useCommissionDraft,
  type CommissionDraft, type LocalCheckOption,
} from "./CommissionDraft";
import { CoverageNotice } from "./CommissionDelivery";
import {
  AgentModelFindings, ReportDownload, ReviewDraftDetails, ReviewOutcome, ReviewQuestions,
} from "./ResearchReviewReads";
import { researchStatus } from "./RuntimeStatus";
import { ResearchActivity } from "./ResearchActivity";

type ID = string | number;
type ReadResult<T> = { data: T | null; error: string; loading: boolean; reload: () => void };
const decimal = /^[1-9]\d*$/;
const costPattern = /^\d{1,9}(\.\d{1,4})?$/;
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
                  #{m.id} v{m.version} · {modelLabel(m)} · 能力{" "}
                    {m.capability || "未标注"} · <code>{m.digest}</code>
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
    goal: "", scope: "", selection: [], includeOriginals: false,
    manifest: presets.manifests[0] && !presets.manifests[0].blocker ? String(presets.manifests[0].id) : "",
    costBudget: "", calls: "4", executions: "2", wall: "300",
    busy: false, unconfirmed: "", error: "",
  };
  const { goal, scope, selection, includeOriginals, manifest, costBudget, calls, executions,
    wall, busy, unconfirmed, localCheck, error } = draft;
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
  const configuration = JSON.stringify([
    manifest, String(selected?.version ?? ""), selected?.digest, Boolean(selected?.blocker),
    String(presets.definition?.id ?? ""), String(presets.definition?.version ?? ""),
  ]);
  const localCheckOption = presets.local_check;
  const checkNeedsReview = localCheckNeedsReview(draft, localCheckOption, configuration);

  function validationError() {
    if (checkNeedsReview) return localCheckText.local_check_unavailable;
    if (includeOriginals && !presets.can_include_originals) return "当前配置不支持随附原文。请取消随附或更换配置。";
    if (sizeIssue || attachmentIssue) return sizeIssue || attachmentIssue;
    if (!goalRunes || !scopeRunes) return "请填写研究目标和授权范围。";
    if (goalRunes > limits.goal_runes || scopeRunes > limits.scope_runes) return "研究目标或授权范围超过字数上限。";
    if (!inputs) return "请至少选择一份允许读取的资料。";
    if (inputs > limits.inputs) return "资料数量超过上限。";
    if (costBudget !== "" && !costPattern.test(costBudget)) {
      return "金额请填写非负十进制数，整数部分最多 9 位，小数部分最多 4 位。";
    }
    if (!decimal.test(wall) || Number(wall) < 20 || Number(wall) > limits.wall_seconds) {
      return `运行时间需为 20 到 ${limits.wall_seconds} 秒之间的整数。`;
    }
    const defaultCalls = localCheck && calls === "";
    const defaultExecutions = localCheck && executions === "";
    if ((!defaultCalls && (!decimal.test(calls) || Number(calls) > limits.max_model_calls)) ||
        (!defaultExecutions && (!decimal.test(executions) || Number(executions) > limits.max_executions))) {
      return "请在标明的范围内填写正整数次数。";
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
            {scopeRunes} / {presets.limits.scope_runes} 字符。{localCheck
              ? "授权应覆盖所选原文，以及适用资料的本机处理。"
              : "系统只允许读取下方选定的原文。"}
            这里填写的要求由模型理解，系统不会逐条执行文字限制。请勿选择不允许模型查看的内容。
          </small>

          <CommissionMaterials
            selection={selection}
            onChange={(items) => edit({ selection: items, includeOriginals: false })}
            limit={presets.limits.inputs}
            byteLimit={presets.limits.input_bytes}
            disabled={busy || !canWrite}
          />

          <label>
            模型与研究配置
            <select value={manifest} onChange={(e) => edit({ manifest: e.target.value, includeOriginals: false })}>
              {!selected && <option disabled value={manifest}>{manifest ? "原配置已不在可选列表中" : "请选择可用配置"}</option>}
              {presets.manifests.map((m) => (
                <option key={String(m.id)} value={String(m.id)} disabled={Boolean(m.blocker)}>
                  {modelLabel(m)} · v{m.version} · #{m.id}
                  {m.blocker && (m.blocker === "deployment_changed" ? " · 部署已变更" : " · 不可用")}
                </option>
              ))}
            </select>
          </label>
          {!unconfirmed && presets.ready && (!selected || selected.blocker) && (
            <p role="status">请选择已获授权的配置。系统不会自动换用其他模型。</p>
          )}

          {(presets.can_include_originals || includeOriginals) && inputs > 0 && (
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

          {canWrite && (localCheck || localCheckOption) && (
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
              模型调用次数上限（{localCheck ? 2 : 1} 到 {presets.limits.max_model_calls}）
              <input
                required={!localCheck}
                inputMode="numeric"
                pattern="[1-9][0-9]*"
                value={calls}
                onChange={(e) => edit({ calls: e.target.value })}
              />
            </label>
          </fieldset>

        </fieldset>
        {issue && (inputs > 0 || goalRunes > 0) && <p role="status">{issue}</p>}
        {includeOriginals ? (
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
