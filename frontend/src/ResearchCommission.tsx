import { useEffect, useState, type FormEvent } from "react";
import { Badge, JsonView, PageHeader, Panel, useRead, useWorkbench } from "./shared";
import { invocationStatus, researchStatus } from "./RuntimeStatus";

type ID = string | number;
type ReadResult<T> = { data: T | null; error: string; loading: boolean; reload: () => void };
const decimal = /^[1-9]\d*$/;
const costPattern = /^\d{1,9}(\.\d{1,4})?$/;
const active = new Set([
  "pending_model",
  "awaiting_model",
  "pending_work",
  "awaiting_work",
  "awaiting_workflow",
  "awaiting_execution",
  "cancelling",
]);

type Ceiling = { expected: number; actual: number; recognized: boolean; enforced: boolean };
type Binding = { kind: string; role: string; id: ID; version: ID; sha256: string };
type ManifestPin = {
  id: ID;
  version: ID;
  profile: string;
  result_profile: string;
  digest: string;
  provider?: string;
  model?: string;
  capability?: string;
};
type Presets = {
  contract_version: number;
  ready: boolean;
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
    max_model_calls: number;
    max_executions: number;
    wall_seconds: number;
  };
};
type AttachmentVersion = { version: number; sha256: string; byte_length: number };
type Attachment = {
  artifact_id: ID;
  name: string;
  filename: string;
  latest_version: number;
  versions: AttachmentVersion[];
};
type MaterialView = {
  material_id: ID;
  name: string;
  body_bytes: number;
  body_sha256: string;
  attachments: Attachment[];
};
type MaterialPage = { contract_version: number; items: MaterialView[]; next_after: ID | null };
type Selection = { body: boolean; artifacts: Record<string, number> };
type RunSummary = { id: ID; state: string; revision: number; goal_id: ID; goal_version: ID; reason?: string };
type RunPage = { contract_version: number; items: RunSummary[]; next_after: ID | null };
type Run = {
  id: ID;
  state: string;
  reason?: string;
  goal_label: string;
  revision: number;
  deadline?: string;
  conversation_id?: ID;
  current_snapshot_id?: ID;
  plan: {
    goal_id?: ID;
    goal_version?: ID;
    manifest_id?: ID;
    manifest_version?: ID;
    definition_id?: ID;
    definition_version?: ID;
    initial_snapshot_id?: ID;
    max_model_calls: number;
    max_executions: number;
    wall_seconds?: number;
    cost_budget?: string;
    tools?: { control: string; tool: string; version?: string; inputs?: Binding[] }[];
    corpus?: { name: string; artifact: Binding }[];
  };
  invocations: {
    id: ID;
    state: string;
    suggested_action?: string;
    rationale?: string;
    unresolved?: string[];
  }[];
  actions: {
    ordinal: number;
    invocation_id: ID;
    capability: string;
    capability_version: string;
    control: string;
    state: string;
    admission?: string;
    execution_id?: ID;
    failure_category?: string;
    observation?: { observation_id: ID; artifact_version: number; label: string };
  }[];
};
type Draft = {
  invocation_id?: ID;
  snapshot_id?: ID;
  model_judgment?: string;
  hypothesis?: string;
  model_statements?: unknown[];
  conditions?: string[];
  unresolved?: string[];
  stop_rationale?: string;
  summary?: string;
  questions?: unknown[];
  sources?: unknown[];
  delegations?: unknown[];
};
type Brief = {
  contract_version: number;
  run: { id: ID; state: string; reason?: string; revision: number };
  draft?: Draft | null;
  report_markdown?: string;
  model_findings?: unknown[];
  recorded_actions?: unknown[];
  ledger_corrections?: string[];
};
type BudgetView = {
  contract_version: number;
  run_id: ID;
  state: string;
  configured: { cost_budget?: string; wall_seconds: number };
  enforced_limits: { max_model_calls: number; max_executions: number; deadline: string };
  metering: {
    recorded_calls: number;
    receipted_calls: number;
    sent_confirmed_calls: number;
    not_sent_calls: number;
    unknown_transport_calls: number;
    unconfirmed_calls: number;
    admitted_actions: number;
  };
  usage: {
    reported_calls: number;
    invalid_calls: number;
    missing_calls: number;
    input_tokens: number;
    output_tokens: number;
    reasoning_tokens: number;
    cache_hit_input_tokens: number;
    cache_write_input_tokens: number;
    uncached_input_tokens: number;
  };
  cost: { available: boolean; estimated?: string; confirmed?: string; reason: string };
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
  database_capacity_below_source: "数据库实际容量限制低于当前源码常量，派发会被拒绝；需要先核对并迁移。",
  database_capacity_unverified: "数据库容量约束无法按规范形式读取，无法确认是否满足运行要求；派发会被拒绝。",
};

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
  const data = presets.data;
  return (
    <Panel title="当前项目可用的研究条件">
      {presets.loading && <p role="status">正在读取项目可用的研究条件…</p>}
      {presets.error && <p role="alert">{presets.error}</p>}
      {data && (
        <div className="stack">
          <p>
            <Badge>{data.ready ? "可发起" : "暂不可发起"}</Badge>{" "}
            {data.ready
              ? "服务端将固定下列对象并建立一次研究运行。"
              : "缺少必要条件，提交会被拒绝；下列缺口需要项目所有者或运维处理。"}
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
          <h3>已发布的研究配置</h3>
          {data.manifests.length === 0 ? (
            <p>项目内没有 research-step 配置。</p>
          ) : (
            <ul>
              {data.manifests.map((m) => (
                <li key={String(m.id)}>
                  #{m.id} v{m.version} · {m.provider || "未标注供应商"} / {m.model || "未标注模型"} · 能力{" "}
                  {m.capability || "未标注"} · <code>{m.digest}</code>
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
            提交上限：目标 {data.limits.goal_runes} 字符、授权范围 {data.limits.scope_runes} 字符、研究输入{" "}
            {data.limits.inputs} 项、模型调用 {data.limits.max_model_calls} 次、执行{" "}
            {data.limits.max_executions} 次、时长 {data.limits.wall_seconds} 秒。
          </p>
        </div>
      )}
    </Panel>
  );
}

// Nothing is pre-selected: the submitted inputs are exactly what the user
// ticked, so a large project cannot silently authorise a whole page of
// materials.
function emptySelection(): Selection {
  return { body: false, artifacts: {} };
}

function selectionCount(selection: Record<string, Selection>): number {
  let total = 0;
  for (const entry of Object.values(selection)) {
    if (entry.body) total += 1;
    total += Object.keys(entry.artifacts).length;
  }
  return total;
}

function CommissionForm({ presets }: { presets: Presets }) {
  const { api, project, navigate, role } = useWorkbench();
  const [goal, setGoal] = useState("");
  const [scope, setScope] = useState("");
  const [query, setQuery] = useState("");
  const [applied, setApplied] = useState("");
  const [after, setAfter] = useState<ID | null>(null);
  const [items, setItems] = useState<MaterialView[]>([]);
  const [nextAfter, setNextAfter] = useState<ID | null>(null);
  const [selection, setSelection] = useState<Record<string, Selection>>({});
  const [loading, setLoading] = useState(false);
  const [listError, setListError] = useState("");
  const [manifest, setManifest] = useState(presets.manifests[0] ? String(presets.manifests[0].id) : "");
  const [costBudget, setCostBudget] = useState("");
  const [calls, setCalls] = useState("4");
  const [executions, setExecutions] = useState("2");
  const [wall, setWall] = useState("300");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const canWrite = role === "editor" || role === "owner";

  async function load(cursor: ID | null, search: string, append: boolean) {
    setLoading(true);
    setListError("");
    try {
      const params = new URLSearchParams({ limit: "50" });
      if (cursor != null) params.set("after", String(cursor));
      if (search) params.set("q", search);
      const page = await api.get<MaterialPage>(
        `/projects/${project}/research-commissions/materials?${params.toString()}`,
      );
      setItems((current) => (append ? [...current, ...page.items] : page.items));
      setNextAfter(page.next_after);
      setSelection((current) => {
        // Selections are independent of the visible query result: searching or
        // clearing must not drop inputs the user already chose.
        const next = { ...current };
        for (const material of page.items) {
          const key = String(material.material_id);
          if (!next[key]) next[key] = emptySelection();
        }
        return next;
      });
    } catch (err) {
      setListError(err instanceof Error ? err.message : "读取材料失败");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load(null, applied, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [project, applied]);

  function toggleBody(material: MaterialView) {
    const key = String(material.material_id);
    setSelection((current) => ({
      ...current,
      [key]: { ...(current[key] ?? emptySelection()), body: !(current[key]?.body ?? false) },
    }));
  }

  function toggleArtifact(material: MaterialView, artifactId: string) {
    const key = String(material.material_id);
    setSelection((current) => {
      const entry = current[key] ?? emptySelection();
      const artifacts = { ...entry.artifacts };
      if (artifacts[artifactId] != null) delete artifacts[artifactId];
      else {
        const attachment = material.attachments.find((a) => String(a.artifact_id) === artifactId);
        artifacts[artifactId] = attachment ? attachment.latest_version : 1;
      }
      return { ...current, [key]: { ...entry, artifacts } };
    });
  }

  function chooseVersion(material: MaterialView, artifactId: string, version: number) {
    const key = String(material.material_id);
    setSelection((current) => {
      const entry = current[key] ?? emptySelection();
      return { ...current, [key]: { ...entry, artifacts: { ...entry.artifacts, [artifactId]: version } } };
    });
  }

  const goalRunes = Array.from(goal.trim()).length;
  const scopeRunes = Array.from(scope.trim()).length;
  const inputs = selectionCount(selection);
  const visibleKeys = new Set(items.map((material) => String(material.material_id)));
  const hiddenSelected = Object.entries(selection).reduce((total, [key, entry]) => {
    if (visibleKeys.has(key)) return total;
    return total + (entry.body ? 1 : 0) + Object.keys(entry.artifacts).length;
  }, 0);
  const withinLimits =
    goalRunes > 0 &&
    goalRunes <= presets.limits.goal_runes &&
    scopeRunes > 0 &&
    scopeRunes <= presets.limits.scope_runes &&
    inputs > 0 &&
    inputs <= presets.limits.inputs &&
    (costBudget === "" || costPattern.test(costBudget)) &&
    Number(calls) >= 1 &&
    Number(calls) <= presets.limits.max_model_calls &&
    Number(executions) >= 1 &&
    Number(executions) <= presets.limits.max_executions &&
    Number(wall) >= 20 &&
    Number(wall) <= presets.limits.wall_seconds;
  const canSubmit = presets.ready && canWrite && withinLimits && !busy;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!canSubmit) return;
    setBusy(true);
    setError("");
    try {
      const materials = Object.entries(selection)
        .map(([materialId, entry]) => ({
          material_id: Number(materialId),
          inputs: [
            ...(entry.body ? [{ kind: "body" }] : []),
            ...Object.entries(entry.artifacts).map(([artifactId, version]) => ({
              kind: "artifact",
              artifact_id: Number(artifactId),
              version,
            })),
          ],
        }))
        .filter((material) => material.inputs.length > 0);
      const key =
        "commission-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 8);
      const created = await api.post<{ run: { id: ID } }>(`/projects/${project}/research-commissions`, {
        request_key: key,
        goal: goal.trim(),
        authorization_scope: scope.trim(),
        materials,
        manifest_id: manifest ? Number(manifest) : undefined,
        cost_budget: costBudget === "" ? undefined : costBudget,
        budget: {
          max_model_calls: Number(calls),
          max_executions: Number(executions),
          wall_seconds: Number(wall),
        },
      });
      navigate("research-commission", { run: String(created.run.id) });
    } catch (err) {
      setError(err instanceof Error ? err.message : "提交失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Panel title="新建研究委托">
      {!canWrite && <p role="alert">当前身份不是编辑者，不能发起研究委托。</p>}
      <form className="stack" onSubmit={submit}>
        <label>
          研究对象与目标
          <textarea
            required
            rows={3}
            value={goal}
            onChange={(e) => setGoal(e.target.value)}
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
            onChange={(e) => setScope(e.target.value)}
            placeholder="说明允许的操作边界与禁止事项。"
          />
        </label>
        <small>
          {scopeRunes} / {presets.limits.scope_runes} 字符
        </small>

        <fieldset>
          <legend>工作区域和资料（明确选择研究输入，最多 {presets.limits.inputs} 项）</legend>
          <div className="toolbar">
            <label>
              按名称搜索
              <input value={query} onChange={(e) => setQuery(e.target.value)} />
            </label>
            <button
              type="button"
              onClick={() => {
                setAfter(null);
                setApplied(query.trim());
              }}
            >
              搜索
            </button>
            <button
              type="button"
              onClick={() => {
                setQuery("");
                setAfter(null);
                setApplied("");
              }}
            >
              清除
            </button>
          </div>
          {loading && <p role="status">正在读取可选材料…</p>}
          {listError && <p role="alert">{listError}</p>}
          {items.length === 0 && !loading && <p>没有符合条件的材料。</p>}
          <ul>
            {items.map((material) => {
              const key = String(material.material_id);
              const entry = selection[key] ?? emptySelection();
              return (
                <li key={key}>
                  <p>
                    #{material.material_id} · {material.name}
                  </p>
                  {material.body_bytes > 0 && (
                    <label>
                      <input
                        type="checkbox"
                        checked={entry.body}
                        onChange={() => toggleBody(material)}
                      />
                      材料正文（{material.body_bytes} 字节 · <code>{material.body_sha256}</code>）
                    </label>
                  )}
                  {material.attachments.length === 0 && material.body_bytes === 0 && (
                    <p>该材料没有可选输入。</p>
                  )}
                  {material.attachments.map((attachment) => {
                    const artifactId = String(attachment.artifact_id);
                    const chosen = entry.artifacts[artifactId];
                    return (
                      <div key={artifactId}>
                        <label>
                          <input
                            type="checkbox"
                            checked={chosen != null}
                            onChange={() => toggleArtifact(material, artifactId)}
                          />
                          附件 #{attachment.artifact_id} · {attachment.name}（{attachment.filename}）
                        </label>
                        {chosen != null && (
                          <label>
                            固定版本
                            <select
                              value={String(chosen)}
                              onChange={(e) =>
                                chooseVersion(material, artifactId, Number(e.target.value))
                              }
                            >
                              {attachment.versions.map((version) => (
                                <option key={version.version} value={String(version.version)}>
                                  v{version.version} · {version.byte_length} 字节 · {version.sha256.slice(0, 12)}
                                  {version.version === attachment.latest_version ? "（最新）" : ""}
                                </option>
                              ))}
                            </select>
                          </label>
                        )}
                      </div>
                    );
                  })}
                </li>
              );
            })}
          </ul>
          {nextAfter != null && (
            <button type="button" disabled={loading} onClick={() => void load(nextAfter, applied, true)}>
              加载更多材料
            </button>
          )}
          <small>
            已选择 {inputs} 项研究输入；提交内容与此处勾选完全一致，服务端不会自行替换或补选附件。
            {hiddenSelected > 0 && ` 其中 ${hiddenSelected} 项不在当前搜索结果中，提交时仍会包含。`}
          </small>
        </fieldset>

        <label>
          模型与研究配置（默认沿用最新已发布配置）
          <select value={manifest} onChange={(e) => setManifest(e.target.value)}>
            {presets.manifests.map((m) => (
              <option key={String(m.id)} value={String(m.id)}>
                #{m.id} v{m.version} · {m.provider || "未标注供应商"} / {m.model || "未标注模型"}
              </option>
            ))}
          </select>
        </label>

        <fieldset>
          <legend>预算</legend>
          <label>
            总费用额度（配置值，当前不强制）
            <input
              inputMode="decimal"
              placeholder="例如 5.00"
              value={costBudget}
              onChange={(e) => setCostBudget(e.target.value)}
            />
          </label>
          <small>
            平台尚无供应商价格与用量数据，费用额度只作为配置记录展示；估算费用、确认费用与未确认消耗在详情页如实标注。
          </small>
          <label>
            运行时间上限（秒，实际强制）
            <input
              required
              inputMode="numeric"
              pattern="[1-9][0-9]*"
              value={wall}
              onChange={(e) => setWall(e.target.value)}
            />
          </label>
          <label>
            计算资源：执行次数上限（实际强制的运行保护）
            <input
              required
              inputMode="numeric"
              pattern="[1-9][0-9]*"
              value={executions}
              onChange={(e) => setExecutions(e.target.value)}
            />
          </label>
          <label>
            高级配置：模型调用次数上限（计量与运行保护，不是费用预算）
            <input
              required
              inputMode="numeric"
              pattern="[1-9][0-9]*"
              value={calls}
              onChange={(e) => setCalls(e.target.value)}
            />
          </label>
        </fieldset>

        <button disabled={!canSubmit}>{busy ? "正在提交…" : "发起研究委托"}</button>
        {error && <p role="alert">{error}</p>}
      </form>
    </Panel>
  );
}

function CommissionHistory() {
  const { project, navigate } = useWorkbench();
  const [after, setAfter] = useState<ID | null>(null);
  const [items, setItems] = useState<RunSummary[]>([]);
  const [nextAfter, setNextAfter] = useState<ID | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const { api } = useWorkbench();

  async function load(cursor: ID | null, append: boolean) {
    setLoading(true);
    setError("");
    try {
      const params = new URLSearchParams({ limit: "20" });
      if (cursor != null) params.set("after", String(cursor));
      const page = await api.get<RunPage>(`/projects/${project}/research-checks?${params.toString()}`);
      setItems((current) => (append ? [...current, ...page.items] : page.items));
      setNextAfter(page.next_after);
    } catch (err) {
      setError(err instanceof Error ? err.message : "读取历史委托失败");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load(null, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [project]);

  return (
    <Panel title="历史研究委托">
      {loading && <p role="status">正在读取历史委托…</p>}
      {error && <p role="alert">{error}</p>}
      {items.length === 0 && !loading && <p>当前身份还没有研究委托。</p>}
      <ul>
        {items.map((run) => (
          <li key={String(run.id)}>
            <button type="button" onClick={() => navigate("research-commission", { run: String(run.id) })}>
              委托 #{run.id}
            </button>{" "}
            · <Badge>{researchStatus(run.state, run.reason)}</Badge> · revision {run.revision}
            {run.reason && ` · ${run.reason}`}
          </li>
        ))}
      </ul>
      {nextAfter != null && (
        <button type="button" disabled={loading} onClick={() => void load(nextAfter, true)}>
          加载更多委托
        </button>
      )}
    </Panel>
  );
}

function CommissionDetail({ runID }: { runID: string }) {
  const { api, project, navigate, params, role } = useWorkbench();
  const base = decimal.test(runID) ? `/projects/${project}/research-checks/${runID}` : null;
  const detail = useRead<Run>(base, "private");
  const brief = useRead<Brief>(base ? `${base}/review-brief` : null, "private");
  const budget = useRead<BudgetView>(
    base ? `/projects/${project}/research-commissions/${runID}/budget` : null,
    "private",
  );
  const run = detail.data;
  const pending = Boolean(run && active.has(run.state));
  const [control, setControl] = useState({ busy: false, error: "", note: "" });
  const canWrite = role === "editor" || role === "owner";

  useEffect(() => {
    if (!pending) return;
    const timer = window.setInterval(() => {
      detail.reload();
      brief.reload();
      budget.reload();
    }, 2000);
    return () => window.clearInterval(timer);
  }, [pending, detail.reload, brief.reload, budget.reload]);

  async function cancel() {
    if (!run || !base) return;
    setControl({ busy: true, error: "", note: "" });
    try {
      await api.post(`${base}/cancel`, { revision: Number(run.revision) });
      setControl({ busy: false, error: "", note: "已请求终止；后端状态更新后显示。" });
      detail.reload();
      brief.reload();
      budget.reload();
    } catch (err) {
      setControl({ busy: false, error: err instanceof Error ? err.message : "终止请求失败", note: "" });
    }
  }

  if (!base) return <p role="alert">运行编号无效。</p>;
  return (
    <div className="stack">
      <Panel title="总览">
        {detail.loading && <p role="status">正在读取研究运行…</p>}
        {detail.error && <p role="alert">{detail.error}</p>}
        {run && (
          <div className="stack">
            <p>
              <Badge>{researchStatus(run.state, run.reason)}</Badge> · 委托 #{run.id} · revision{" "}
              {run.revision}
            </p>
            <p>{run.goal_label}</p>
            {run.reason && (
              <p>
                服务状态依据 · <code>{run.reason}</code>
              </p>
            )}
            {run.deadline && <p>截止时间 · {run.deadline}</p>}
            <p>运行完成不等于研究质量通过；质量结论需要独立复核与验收。</p>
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
            <h3>本次提交的研究输入</h3>
            {run.plan.corpus?.length ? (
              <ul>
                {run.plan.corpus.map((entry) => (
                  <li key={entry.name}>
                    {entry.name} · 制品 #{entry.artifact.id} v{entry.artifact.version} ·{" "}
                    <code>{entry.artifact.sha256}</code>
                  </li>
                ))}
              </ul>
            ) : (
              <p>本次运行没有研究输入。</p>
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

      <Panel title="过程">
        {run && (
          <div className="stack">
            <p>
              已记录调用 {run.invocations.length} 次 · 已接纳行动 {run.actions.length} 次
            </p>
            <ol>
              {run.invocations.map((round) => (
                <li key={String(round.id)}>
                  <button
                    type="button"
                    onClick={() => navigate("context", { invocation: String(round.id) })}
                  >
                    Invocation #{round.id}
                  </button>
                  {" · "}
                  {invocationStatus(round.state)}
                  {round.suggested_action && (
                    <p>
                      模型原始行动 · <code>{round.suggested_action}</code>
                      {round.rationale && ` · ${round.rationale}`}
                    </p>
                  )}
                  {!!round.unresolved?.length && <p>未决事项 · {round.unresolved.join("；")}</p>}
                </li>
              ))}
            </ol>
            {run.actions.length === 0 ? (
              <p>暂无已接纳的操作。</p>
            ) : (
              <ul>
                {run.actions.map((action) => (
                  <li key={action.ordinal}>
                    #{action.ordinal} · {action.control} · {action.capability}{" "}
                    {action.capability_version} · {action.state}
                    {action.admission && ` · ${action.admission}`}
                    {action.failure_category && ` · ${action.failure_category}`}
                    {action.execution_id && (
                      <>
                        {" "}
                        <button
                          type="button"
                          onClick={() =>
                            navigate("research-workbench", {
                              ...Object.fromEntries(params),
                              researchRun: String(run.id),
                              id: String(action.execution_id),
                              receipt: "research",
                            })
                          }
                        >
                          Execution #{action.execution_id}
                        </button>
                      </>
                    )}
                    {action.observation && (
                      <p>
                        <button
                          type="button"
                          onClick={() =>
                            navigate("exploration", {
                              node: String(action.observation?.observation_id),
                              version: String(action.observation?.artifact_version),
                            })
                          }
                        >
                          Observation #{action.observation.observation_id}
                        </button>{" "}
                        · {action.observation.label}
                      </p>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </Panel>

      <Panel title="研究认识">
        {brief.loading && <p role="status">正在读取已保存的研究记录…</p>}
        {brief.error && <p role="alert">{brief.error}</p>}
        {brief.data && (
          <div className="stack">
            {!!brief.data.ledger_corrections?.length && (
              <section>
                <h3>账本更正（权威记录优先于叙述）</h3>
                <ul>
                  {brief.data.ledger_corrections.map((note) => (
                    <li key={note}>{note}</li>
                  ))}
                </ul>
              </section>
            )}
            {brief.data.draft ? (
              <section className="stack">
                {brief.data.draft.model_judgment && (
                  <p>
                    模型判断 · <code>{brief.data.draft.model_judgment}</code>
                  </p>
                )}
                {brief.data.draft.hypothesis && <p>模型假设 · {brief.data.draft.hypothesis}</p>}
                {brief.data.draft.summary && <p>收束说明 · {brief.data.draft.summary}</p>}
                {brief.data.draft.stop_rationale && (
                  <p>停止理由 · {brief.data.draft.stop_rationale}</p>
                )}
                {!!brief.data.draft.conditions?.length && (
                  <p>适用条件 · {brief.data.draft.conditions.join("；")}</p>
                )}
                {!!brief.data.draft.unresolved?.length && (
                  <p>未决事项 · {brief.data.draft.unresolved.join("；")}</p>
                )}
                {!!brief.data.draft.questions?.length && (
                  <section>
                    <h3>问题与检查</h3>
                    <JsonView value={brief.data.draft.questions} />
                  </section>
                )}
                {!!brief.data.draft.sources?.length && (
                  <section>
                    <h3>本轮引用来源</h3>
                    <JsonView value={brief.data.draft.sources} />
                  </section>
                )}
              </section>
            ) : (
              <p>运行尚未结束，当前只有已记录的操作；结论以账本与正式复核为准。</p>
            )}
            {!!brief.data.recorded_actions?.length && (
              <section>
                <h3>已记录操作</h3>
                <JsonView value={brief.data.recorded_actions} />
              </section>
            )}
          </div>
        )}
      </Panel>

      <Panel title="成果">
        {brief.data && (
          <div className="stack">
            {!!brief.data.model_findings?.length ? (
              <section>
                <h3>候选发现（未经正式复核）</h3>
                <JsonView value={brief.data.model_findings} />
              </section>
            ) : (
              <p>当前没有候选发现。零发现可以是诚实结果，需要看覆盖与局限。</p>
            )}
            {brief.data.report_markdown ? (
              <section>
                <h3>阶段报告</h3>
                <pre className="research-body" tabIndex={0}>
                  {brief.data.report_markdown}
                </pre>
              </section>
            ) : (
              <p>尚无阶段报告。</p>
            )}
            <div className="toolbar">
              <button type="button" onClick={() => navigate("findings")}>
                打开发现与证据
              </button>
              <button type="button" onClick={() => navigate("reviews")}>
                打开独立复核
              </button>
            </div>
          </div>
        )}
      </Panel>

      <Panel title="预算与资源">
        {budget.loading && <p role="status">正在读取预算与计量状态…</p>}
        {budget.error && <p role="alert">{budget.error}</p>}
        {budget.data && (
          <div className="stack">
            <h3>用户配置额度</h3>
            <dl className="record-list">
              <dt>总费用额度</dt>
              <dd>
                {budget.data.configured.cost_budget
                  ? `${budget.data.configured.cost_budget}（配置值，当前不强制）`
                  : "未配置"}
              </dd>
              <dt>运行时间</dt>
              <dd>{budget.data.configured.wall_seconds} 秒（已强制）</dd>
            </dl>
            <h3>实际生效限制（运行保护与计量，不是费用预算）</h3>
            <dl className="record-list">
              <dt>模型调用上限</dt>
              <dd>{budget.data.enforced_limits.max_model_calls}</dd>
              <dt>执行上限</dt>
              <dd>{budget.data.enforced_limits.max_executions}</dd>
              <dt>截止时间</dt>
              <dd>{budget.data.enforced_limits.deadline}</dd>
            </dl>
            <h3>实际计量</h3>
            <dl className="record-list">
              <dt>已记录调用</dt>
              <dd>{budget.data.metering.recorded_calls}</dd>
              <dt>已有供应商回执</dt>
              <dd>{budget.data.metering.receipted_calls}</dd>
              <dt>确认已发出</dt>
              <dd>{budget.data.metering.sent_confirmed_calls}</dd>
              <dt>确认未发出</dt>
              <dd>{budget.data.metering.not_sent_calls}</dd>
              <dt>传输结果未知</dt>
              <dd>{budget.data.metering.unknown_transport_calls}</dd>
              <dt>未确认消耗（无回执或结果未知）</dt>
              <dd>{budget.data.metering.unconfirmed_calls}</dd>
              <dt>已接纳行动</dt>
              <dd>{budget.data.metering.admitted_actions}</dd>
            </dl>
            <h3>供应商报告的 token 用量（计量，不是费用）</h3>
            <dl className="record-list">
              <dt>报告用量的调用</dt>
              <dd>{budget.data.usage.reported_calls}</dd>
              <dt>用量缺失 / 无效的调用</dt>
              <dd>
                {budget.data.usage.missing_calls} / {budget.data.usage.invalid_calls}（不估算）
              </dd>
              <dt>输入 token</dt>
              <dd>{budget.data.usage.input_tokens}</dd>
              <dt>输出 token</dt>
              <dd>{budget.data.usage.output_tokens}</dd>
              <dt>推理 token</dt>
              <dd>{budget.data.usage.reasoning_tokens}</dd>
              <dt>缓存命中 / 写入 token</dt>
              <dd>
                {budget.data.usage.cache_hit_input_tokens} / {budget.data.usage.cache_write_input_tokens}
              </dd>
              <dt>未缓存输入 token</dt>
              <dd>{budget.data.usage.uncached_input_tokens}</dd>
            </dl>
            <h3>费用</h3>
            {budget.data.cost.available ? (
              <dl className="record-list">
                <dt>估算费用</dt>
                <dd>{budget.data.cost.estimated ?? "无"}</dd>
                <dt>确认费用</dt>
                <dd>{budget.data.cost.confirmed ?? "无"}</dd>
              </dl>
            ) : (
              <p role="note">
                <Badge>未实现</Badge> {budget.data.cost.reason}
              </p>
            )}
          </div>
        )}
      </Panel>

      <Panel title="管理">
        {run && (
          <div className="stack">
            <div className="toolbar">
              <button
                type="button"
                disabled={!canWrite || !pending || control.busy}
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
              终止会请求后端停止：请求受理后不再接纳新操作，在途工作按后端状态收敛；页面只在后端状态变化后更新。暂停需要新增运行状态与数据库迁移，本批未获授权，未实现。
            </small>
            {control.note && <p role="status">{control.note}</p>}
            {control.error && <p role="alert">{control.error}</p>}
          </div>
        )}
      </Panel>
    </div>
  );
}

export default function ResearchCommission() {
  const { project, params, navigate } = useWorkbench();
  const runID = params.get("run") ?? "";
  const presets = useRead<Presets>(
    runID ? null : `/projects/${project}/research-commissions/presets`,
    "project",
  );
  return (
    <main className="research-page">
      <PageHeader
        title="研究委托"
        subtitle="从目标与明确选定的资料发起一次可管理的研究委托，并查看真实状态、依据与停止原因。"
        action={
          <div className="toolbar">
            <button type="button" onClick={() => navigate("research-workbench")}>
              研究运行工作台
            </button>
            <button type="button" onClick={() => navigate("materials")}>
              材料与制品
            </button>
          </div>
        }
      />
      {runID ? (
        <CommissionDetail runID={runID} />
      ) : (
        <div className="stack">
          <PresetsPanel presets={presets} />
          {presets.data && <CommissionForm presets={presets.data} />}
          <CommissionHistory />
        </div>
      )}
    </main>
  );
}
