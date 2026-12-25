import { Badge, Panel, useRead, useWorkbench } from "./shared";

type ID = string | number;
type Assignment = {
  state: string;
  question_key?: string;
  scope?: string;
  purpose?: string;
  summary?: string;
  citations?: number[];
};
type Worker = { name: string; description?: string; state: string; assignments?: Assignment[] };
type Check = { check: string; outcome?: string; evidence?: string; basis?: string; worker?: string; pending?: boolean };
type Question = { key: string; statement: string; state: string; raised_by?: string; reason?: string; checks?: Check[] };
type Evidence = { observation_id: ID; control: string; worker?: string; label?: string; digest?: string };
type Disagreement = { question_key: string; statement: string; state: string; checks?: Check[] };
type Unresolved = { question_key: string; statement: string; state: string; pending_checks?: string[]; reason?: string };
type SharedNote = {
  id: number;
  author: string;
  kind: string;
  surface_key?: string;
  note: string;
  at_round: number;
};
type WorkingSet = {
  active_focus?: string;
  recorded_findings?: number;
  shared_notes?: SharedNote[];
};
type SurfaceItem = {
  key: string;
  surface_type: string;
  label?: string;
  status: string;
  static_seen?: boolean;
  dynamic_tested?: boolean;
  claimed_by?: string;
};
type GraphSummary = {
  asset_nodes: number;
  asset_edges: number;
  exploration_nodes: number;
  exploration_edges: number;
};
type Blackboard = {
  contract_version: number;
  run: { state: string; revision: ID; goal_label?: string; reason?: string };
  workers: Worker[];
  questions: Question[];
  evidence?: Evidence[];
  disagreements?: Disagreement[];
  unresolved?: Unresolved[];
  working_set?: WorkingSet;
  surface_coverage?: SurfaceItem[];
  graph_summary?: GraphSummary;
};

const noteKinds: Record<string, string> = {
  clue: "线索", decision: "决策", handoff: "交接", warning: "警示",
};
const stateNames: Record<string, string> = {
  open: "未决", answered: "已支持", refuted: "已反驳", unanswerable: "缺少条件", unresolved: "预算或时间耗尽",
  idle: "空闲", active: "执行中", returned: "已返回", budget_exhausted: "预算耗尽", failed: "失败", cancelled: "已取消",
  supports: "支持", contradicts: "反驳", inconclusive: "未定",
  finished: "已完成", blocked: "已停止", pending_model: "等待模型", awaiting_model: "等待模型",
  verified: "已验证", probed: "已动态探测", in_progress: "进行中", unclaimed: "未认领",
};

function label(value: string | undefined, fallback = "未标注") {
  return value ? stateNames[value] ?? value : fallback;
}

// This is a read-only projection. The authoritative state stays in the
// research ledger; every panel refresh asks for the same run snapshot again.
export function ResearchBlackboardPanel({ runID }: { runID: string }) {
  const { project } = useWorkbench();
  const path = /^[1-9]\d*$/.test(runID)
    ? `/projects/${project}/research-checks/${runID}/blackboard` : null;
  const board = useRead<Blackboard>(path, "private");
  const data = board.data;
  return (
    <Panel title="共享黑板（当前任务公共工作记忆）">
      {board.loading && <p role="status">{data ? "正在刷新共享黑板，已保留上次内容。" : "正在读取共享黑板…"}</p>}
      {board.error && <div role="alert">
        <p>{board.error}</p>
        <button type="button" onClick={board.reload}>重新读取共享黑板</button>
      </div>}
      <div className="toolbar">
        <button type="button" disabled={!path || board.loading} onClick={board.reload}>刷新共享黑板</button>
        <small>只显示当前任务公共信息；提问、检查、Worker 结论和证据均来自同一运行账本。</small>
      </div>
      {data && (
        <div className="stack">
          <p>
            <strong>当前目标</strong>　{data.run.goal_label || "未标注目标"}　
            <Badge>{label(data.run.state)}</Badge>
          </p>

          {data.working_set?.active_focus && (
            <p>
              <strong>当前阶段焦点</strong>　{data.working_set.active_focus}
            </p>
          )}

          {!!data.working_set?.shared_notes?.length && (
            <section>
              <h3>共享协同笔记（双向黑板）</h3>
              <ul>
                {data.working_set.shared_notes.map((item) => (
                  <li key={item.id}>
                    <Badge>{noteKinds[item.kind] ?? item.kind}</Badge>{" "}
                    <strong>{item.author}</strong>{" "}
                    <small>· 第 {item.at_round} 轮</small>
                    {item.surface_key && <small> · <code>{item.surface_key}</code></small>}
                    <div>{item.note}</div>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {(data.graph_summary || Boolean(data.surface_coverage?.length)) && (
            <section>
              <h3>双图谱与攻击面覆盖</h3>
              {data.graph_summary && (
                <p>
                  资产图谱：{data.graph_summary.asset_nodes} 节点 / {data.graph_summary.asset_edges} 边 ·{" "}
                  探索图谱：{data.graph_summary.exploration_nodes} 节点 / {data.graph_summary.exploration_edges} 边
                </p>
              )}
              {!!data.surface_coverage?.length && (
                <details>
                  <summary>攻击面覆盖清单（{data.surface_coverage.length} 项）</summary>
                  <ul>
                    {data.surface_coverage.slice(0, 25).map((item) => (
                      <li key={item.key}>
                        <code>{item.key}</code>{" "}
                        <Badge>{label(item.status)}</Badge>
                        {item.static_seen && <small> · 静态已阅</small>}
                        {item.dynamic_tested && <small> · 动态已测</small>}
                        {item.claimed_by && <small> · {item.claimed_by}</small>}
                      </li>
                    ))}
                  </ul>
                </details>
              )}
            </section>
          )}

          <section>
            <h3>研究协作 Worker</h3>
            {data.workers.length === 0 ? <p>本运行没有固定 Worker。</p> : (
              <ul>
                {data.workers.map((worker) => {
                  const last = worker.assignments?.at(-1);
                  return (
                    <li key={worker.name}>
                      <strong>{worker.name}</strong>{" "}
                      <Badge>{label(worker.state)}</Badge>
                      {worker.description && <small> · {worker.description}</small>}
                      {last?.summary && <p>{last.summary}</p>}
                    </li>
                  );
                })}
              </ul>
            )}
          </section>

          <section>
            <h3>关键问题、判断与检查</h3>
            {data.questions.length === 0 ? <p>当前尚未登记可检验的问题。</p> : (
              <ul>
                {data.questions.map((question) => (
                  <li key={question.key}>
                    <strong>{question.statement}</strong>{" "}
                    <Badge>{label(question.state)}</Badge>
                    {question.reason && <small> · {question.reason}</small>}
                    {question.checks && question.checks.length > 0 && (
                      <ul>
                        {question.checks.map((check, index) => (
                          <li key={check.check + "/" + index}>
                            {check.check}：{check.pending ? "待检查" : label(check.outcome)}
                            {check.worker && <> · Worker <strong>{check.worker}</strong></>}
                            {check.evidence && <> · {check.evidence}</>}
                            {check.basis && <div><small>{check.basis}</small></div>}
                          </li>
                        ))}
                      </ul>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>

          {!!data.disagreements?.length && (
            <section>
              <h3>关键分歧</h3>
              <ul>
                {data.disagreements.map((item) => (
                  <li key={item.question_key}>
                    <strong>{item.statement}</strong>
                    <ul>
                      {item.checks?.map((check, index) => (
                        <li key={check.check + "/" + index}>
                          {check.check}：{label(check.outcome)}
                          {check.worker && <> · Worker <strong>{check.worker}</strong></>}
                          {check.evidence && <> · {check.evidence}</>}
                        </li>
                      ))}
                    </ul>
                  </li>
                ))}
              </ul>
            </section>
          )}

          {!!data.unresolved?.length && (
            <section>
              <h3>未决事项</h3>
              <ul>
                {data.unresolved.map((item) => (
                  <li key={item.question_key}>
                    <strong>{item.statement}</strong>{" "}
                    <Badge>{label(item.state)}</Badge>
                    {item.pending_checks?.length ? <small> · 待检查：{item.pending_checks.join("、")}</small> : null}
                    {item.reason && <div><small>{item.reason}</small></div>}
                  </li>
                ))}
              </ul>
            </section>
          )}

          {!!data.evidence?.length && (
            <details>
              <summary>重要证据引用（{data.evidence.length} 次实际观察）</summary>
              <ul>
                {data.evidence.slice(-20).map((item, index) => (
                  <li key={Number(item.observation_id) + "/" + index}>
                    observation #{item.observation_id} · {item.control}
                    {item.worker && <> · <strong>{item.worker}</strong></>}
                    {item.label && <> · {item.label}</>}
                  </li>
                ))}
              </ul>
              <small>此列表是运行账本中的观察投影，不是 Worker 摘要或最终结论。</small>
            </details>
          )}
        </div>
      )}
    </Panel>
  );
}
