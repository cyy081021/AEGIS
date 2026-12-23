import { useState } from "react";
import { Badge, useWorkbench } from "../shared";

type SeededComponent = {
  kind: string;
  key: string;
  version: number;
  created: boolean;
};

type SeedResponse = {
  contract_version: number;
  components: SeededComponent[];
};

export function RedTeamFactorySeed() {
  const { api, project } = useWorkbench();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [items, setItems] = useState<SeededComponent[] | null>(null);

  async function seedCatalog() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const resp = await api.post<SeedResponse>(
        `/projects/${project}/agent-configs/components/seed-redteam`,
        {},
      );
      setItems(resp.components ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : "初始化标准红队组件目录失败");
    } finally {
      setBusy(false);
    }
  }

  const createdCount = items ? items.filter((item) => item.created).length : 0;
  const existingCount = items ? items.length - createdCount : 0;

  return (
    <section className="stack" aria-label="Agent Factory 标准红队组件目录">
      <p>
        幂等注入 20 项受治理的标准红队组件（角色、领域、模板、三类任务工作流、预算与分层推理参数，内含
        <code>requires/conflicts</code> 依赖冲突规则）。已存在的组件版本保持不变。
      </p>
      <div className="toolbar">
        <button type="button" className="primary" disabled={busy} onClick={seedCatalog}>
          {busy ? "正在初始化红队组件目录…" : "一键初始化标准红队组件目录（20 项）"}
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
      {items && (
        <div className="stack">
          <p role="status">
            <Badge>已就绪 {items.length} 项</Badge>{" "}
            本次新建 {createdCount} 项，保留既有 {existingCount} 项。
          </p>
          <details>
            <summary>查看已注入组件清单（{items.length} 项）</summary>
            <ul>
              {items.map((item) => (
                <li key={`${item.kind}:${item.key}@${item.version}`}>
                  <code>{item.kind}:{item.key}@v{item.version}</code>{" "}
                  <Badge>{item.created ? "新建" : "已存在"}</Badge>
                </li>
              ))}
            </ul>
          </details>
        </div>
      )}
    </section>
  );
}
