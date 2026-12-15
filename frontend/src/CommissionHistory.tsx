import { useCallback, useEffect, useId, useRef, useState } from "react";
import { Badge, Panel, useWorkbench } from "./shared";
import { canReadRuns } from "./useResearchRecord";
import type { RunPage, RunSummary } from "./ResearchReviewReads";
import { researchStatus } from "./RuntimeStatus";
import "./commission-inputs.css";

type ID = string | number;

function HistoryEntry({ run }: { run: RunSummary }) {
  const { navigate } = useWorkbench();
  const updated = run.updated_at ? new Date(run.updated_at) : null;
  const id = String(run.id);
  const description = useId();
  return <li>
    <div id={description}>
      <strong className="document-summary">{run.goal_label || "未记录目标名称"}</strong>
      {run.material_commission && run.reading_summary && <small>{run.reading_summary}</small>}
      {updated && !Number.isNaN(updated.valueOf()) && (
        <small>更新于 <time dateTime={run.updated_at}>{updated.toLocaleString("zh-CN")}</time></small>
      )}
    </div>
    <Badge>{run.progress || researchStatus(run.state, run.reason)}</Badge>
    {run.material_commission
      ? <button type="button" aria-describedby={description} onClick={() => navigate("research-commission", { run: id })}>委托 #{id}</button>
      : <button type="button" aria-describedby={description} onClick={() => navigate("research-workbench", { researchRun: id })}>查看运行 #{id}</button>}
  </li>;
}

export function CommissionHistory({ recent = false }: { recent?: boolean }) {
  const { actor, project, role, privateReadEpoch } = useWorkbench();
  if (!canReadRuns(role)) return recent ? null : <p>需要项目编辑权限才能查看自己的历史委托。</p>;
  if (privateReadEpoch === null) return <p role="status">正在核验历史委托的访问权限…</p>;
  // Discard the entire paged list immediately when its visibility changes.
  return <AuthorizedHistory key={JSON.stringify([actor, project, role, privateReadEpoch, recent])} recent={recent} />;
}

function AuthorizedHistory({ recent }: { recent: boolean }) {
  const { api, project, navigate, epoch } = useWorkbench();
  const [items, setItems] = useState<RunSummary[]>([]);
  const [nextAfter, setNextAfter] = useState<ID | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);
  const load = useCallback(async (cursor: ID | null) => {
    pending.current?.abort();
    const request = new AbortController();
    pending.current = request;
    setLoading(true);
    setError("");
    try {
      const params = new URLSearchParams({ limit: recent ? "3" : "20", sort: "-id" });
      if (cursor != null) params.set("after", String(cursor));
      const page = await api.get<RunPage>(`/projects/${project}/research-checks?${params.toString()}`, request.signal);
      if (request.signal.aborted) return;
      if (page.contract_version !== 1) throw new Error("运行列表版本暂不支持。");
      setItems((current) => (cursor == null ? page.items : [...current, ...page.items]));
      setNextAfter(page.next_after);
    } catch (err) {
      if (request.signal.aborted) return;
      setItems([]);
      setNextAfter(null);
      setError(err instanceof Error ? err.message : "读取历史委托失败");
    } finally {
      if (!request.signal.aborted) setLoading(false);
    }
  }, [api, project, recent]);

  // Refresh the short overview on project events. Keep explicit pages stable while browsing.
  const refresh = recent ? epoch : 0;
  useEffect(() => {
    void load(null);
    return () => pending.current?.abort();
  }, [load, refresh]);

  return (
    <Panel title={recent ? "我最近提交的研究" : "历史研究委托"}
      action={recent
        ? <button type="button" onClick={() => navigate("research-commission", { history: "1" })}>全部研究记录</button>
        : <button type="button" onClick={() => void load(null)} disabled={loading}>刷新历史委托</button>}>
      {!recent && <p>最近提交的排在前面。其他研究运行可在工作台查看。</p>}
      {loading && <p role="status">正在读取历史委托…</p>}
      {error && <p role="alert">{error}</p>}
      {items.length === 0 && !loading && !error && <p>当前身份还没有研究委托。</p>}
      <ul className="commission-history">
        {items.map((run) => <HistoryEntry key={String(run.id)} run={run} />)}
      </ul>
      {!recent && nextAfter != null && (
        <button type="button" disabled={loading} onClick={() => void load(nextAfter)}>
          加载更多委托
        </button>
      )}
    </Panel>
  );
}
