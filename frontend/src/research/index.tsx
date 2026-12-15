import React, { FormEvent, useState } from "react";
import {
  Badge,
  Empty,
  PageHeader,
  Pager,
  Panel,
  useRead,
  useWorkbench,
} from "../shared";
import type { ApiClient } from "../api";
import { ArtifactTransfer } from "../ArtifactTransfer";
import { useCommissionDraft } from "../CommissionDraft";

type Page<T> = { items: T[]; next_after?: string | number | null };
type Material = { id: string | number; name: string; body?: string };
type Artifact = {
  id: string | number;
  material_id: string | number;
  name: string;
  filename: string;
  version: number;
  sha256: string;
  byte_length: number;
  created_at: string;
};
type Node = {
  id: string | number;
  graph: string;
  kind: string;
  key: string;
  archived: boolean;
  version: number;
  label: string;
  artifact_id: string | number;
  artifact_version: number;
  created_at: string;
};
type Edge = {
  id: string | number;
  from_node_id: string | number;
  from_version: number;
  to_node_id: string | number;
  to_version: number;
  kind: string;
  created_at: string;
};
type Finding = {
  id: string | number;
  goal_id: string | number;
  goal_version: number;
  conclusion_id: string | number;
  conclusion_version: number;
  revision: number;
  evidence_set_version?: number;
  status?: string;
  agent_assessment?: {
    contract: string;
    disposition: string;
    conclusion_version: number;
    artifact_id: string | number;
    artifact_version: number;
    reason?: string;
    previous?: { conclusion_version: number };
  };
};
type Link = {
  id: string | number;
  evidence_id: string | number;
  observation_id: string | number;
  observation_version: number;
};
type Review = {
  id: string | number;
  finding_id: string | number;
  revision: number;
  status: string;
  link_id?: string | number;
  evidence_set_version?: number;
  rationale: string;
  edge_id?: string | number | null;
  actor: string;
  recorded_at: string;
};
type Acceptance = {
  id: string | number;
  finding_id: string | number;
  review_id: string | number;
  actor: string;
  recorded_at: string;
  rationale: string;
  current: boolean;
  goal_id: string | number;
  goal_version: number;
};
type EvidenceSet = {
  version: number;
  revision: number;
  items: { link_id: string | number; edge_id: string | number }[];
  current?: boolean;
};
const pageOf = <T,>(x: Page<T> | T[] | null): Page<T> =>
  Array.isArray(x) ? { items: x } : x || { items: [] };
const q = (v: unknown) => encodeURIComponent(String(v));
const projectPath = (p: string) => `/projects/${q(p)}`;
const graphPath = (p: string, graph: "asset" | "exploration") =>
  `${projectPath(p)}/graphs/${graph}`;

function useNotice() {
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const run = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true);
    setMessage("");
    try {
      await fn();
      setMessage(done);
    } catch (e) {
      setMessage(
        e instanceof Error ? e.message : "操作失败，请检查权限或输入后重试。",
      );
    } finally {
      setBusy(false);
    }
  };
  return { message, busy, run };
}
function Notice({ children }: { children: React.ReactNode }) {
  return (
    <div className="notice" role="status">
      {children}
    </div>
  );
}
function useList<T>(path: string | null) {
  const result = useRead<Page<T> | T[]>(path);
  return { ...result, page: pageOf(result.data) };
}
function Field({
  label,
  children,
}: {
  label: string;
  children: React.ReactNode;
}) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
    </label>
  );
}
function TextInput(props: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input {...props} />;
}
function TextArea(props: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...props} />;
}
function idOf(x: unknown) {
  return String(x ?? "");
}

export function AgentAssessmentStatus({ assessment }: { assessment?: Finding["agent_assessment"] }) {
  if (!assessment) return null;
  let message: string;
  if (assessment.disposition === "withdrawn") {
    message = `Agent 评估已撤回，不属于当前有效候选 · 结论 v${assessment.conclusion_version}`;
  } else if (assessment.disposition === "revised") {
    message = `Agent 评估已修订 · 结论 v${assessment.previous?.conclusion_version ?? "?"} → v${assessment.conclusion_version}`;
  } else {
    message = `Agent 评估状态：${assessment.disposition} · 结论 v${assessment.conclusion_version}`;
  }
  return (
    <small className="muted" aria-label="Agent 评估状态">
      {message}{assessment.reason ? ` · 原因：${assessment.reason}` : ""}（与正式独立复核分开）
    </small>
  );
}

type ResearchProps = {
  project: string;
  api: ApiClient;
  params: URLSearchParams;
  navigate: (page: string, params?: Record<string, string>) => void;
  role: string;
};
function Materials({ project, api, params, navigate, role }: ResearchProps) {
  const { draft } = useCommissionDraft();
  const [materialAfter, setMaterialAfter] = useState(""),
    [artifactAfter, setArtifactAfter] = useState("");
  const list = useList<Material>(
    `${projectPath(project)}/materials?limit=50${materialAfter ? `&after=${q(materialAfter)}` : ""}`,
  );
  const materialID = params.get("id");
  const detail = useRead<Material>(
    materialID ? `${projectPath(project)}/materials/${q(materialID)}` : null,
  );
  const artifacts = useList<Artifact>(
    `${projectPath(project)}/artifacts?limit=50${artifactAfter ? `&after=${q(artifactAfter)}` : ""}`,
  );
  const canEdit = role === "owner" || role === "editor";
  const [name, setName] = useState("");
  const [body, setBody] = useState("");
  const [artifactName, setArtifactName] = useState("");
  const [filename, setFilename] = useState("");
  const [content, setContent] = useState("");
  // The route ID is the initial value of the actual submitted field. A
  // cleared or invalid value must never fall back to another material.
  const [artifactMaterial, setArtifactMaterial] = useState(materialID ?? "");
  const validMaterial = /^[1-9]\d{0,18}$/.test(artifactMaterial) && BigInt(artifactMaterial) <= 9223372036854775807n;
  const [previewKey, setPreviewKey] = useState("");
  const notice = useNotice();
  const createMaterial = (e: FormEvent) => {
    e.preventDefault();
    void notice.run(async () => {
      await api.post(`${projectPath(project)}/materials`, { name, body });
      setName("");
      setBody("");
      list.reload();
    }, "材料已添加");
  };
  const createArtifact = (e: FormEvent) => {
    e.preventDefault();
    if (!validMaterial || !canEdit || notice.busy) return;
    void notice.run(async () => {
      await api.post(`${projectPath(project)}/artifacts`, {
        material_id: BigInt(artifactMaterial),
        name: artifactName,
        filename,
        content_base64: btoa(unescape(encodeURIComponent(content))),
      });
      setContent("");
      setArtifactName("");
      setFilename("");
      artifacts.reload();
    }, "制品版本 1 已创建");
  };
  const openArtifact = async (a: Artifact) =>
    navigate("materials", {
      id: idOf(a.material_id),
      artifact: idOf(a.id),
      version: String(a.version),
    });
  const artifactID = params.get("artifact"),
    version = params.get("version");
  const currentArtifactKey =
    artifactID && version ? `${artifactID}:${version}` : "";
  const artifactDetail = useRead<{ content_base64: string }>(
    currentArtifactKey && previewKey === currentArtifactKey
      ? `${projectPath(project)}/artifacts/${q(artifactID)}/versions/${q(version)}`
      : null,
  );
  return (
    <main className="research-page">
      <PageHeader
        title="材料与制品"
        subtitle="材料正文按需读取；制品保留不可变版本和校验摘要。"
        action={draft && <button className="btn" type="button" onClick={() => navigate("research-commission")}>
          返回委托草稿
        </button>}
      />
      <div className="grid2">
        <Panel title="项目材料">
          <form className="stack" onSubmit={createMaterial}>
            <Field label="材料名称">
              <TextInput
                required
                maxLength={200}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </Field>
            <Field label="材料正文">
              <TextArea
                required
                rows={4}
                value={body}
                onChange={(e) => setBody(e.target.value)}
              />
            </Field>
            <button className="btn primary" disabled={notice.busy || !canEdit}>
              添加材料
            </button>
          </form>
          {!canEdit && (
            <p className="muted">
              当前角色为只读；添加材料需要编辑者或所有者。
            </p>
          )}
          {list.loading ? (
            <p className="muted">正在读取材料…</p>
          ) : list.page.items.length ? (
            <div className="record-list">
              {list.page.items.map((m) => (
                <button
                  className="record"
                  key={idOf(m.id)}
                  onClick={() => navigate("materials", { id: idOf(m.id) })}
                >
                  <strong>{m.name}</strong>
                  <small>材料 #{idOf(m.id)}</small>
                </button>
              ))}
            </div>
          ) : (
            <Empty>还没有材料。添加材料后，可为它建立带版本的制品。</Empty>
          )}
          <Pager
            after={materialAfter}
            next={list.page.next_after}
            onChange={setMaterialAfter}
          />
        </Panel>
        <Panel
          title={detail.data ? `材料详情 · ${detail.data.name}` : "制品版本"}
        >
          {detail.data ? (
            <div className="detail">
              <div>
                <Badge>材料 #{materialID}</Badge>
              </div>
              <pre className="research-body">{detail.data.body}</pre>
            </div>
          ) : (
            <p className="muted">从左侧选择材料查看正文。</p>
          )}
          {currentArtifactKey && (
            <div className="detail">
              <button
                className="btn"
                onClick={() => setPreviewKey(currentArtifactKey)}
              >
                读取文本预览
              </button>
              {artifactDetail.loading && (
                <p className="muted">正在读取版本正文…</p>
              )}
              {artifactDetail.error && (
                <p className="notice" role="status">
                  JSON 正文预览不可用；请使用下方“制品文件”中的原件下载。
                </p>
              )}
              {artifactDetail.data && (
                <>
                  <h3>
                    制品 #{artifactID} · 版本 {version}
                  </h3>
                  <p className="muted">
                    只显示 UTF-8 文本预览。非文本原件请下载固定版本文件。
                  </p>
                  <pre className="research-body">
                    {decodeArtifact(artifactDetail.data.content_base64)}
                  </pre>
                </>
              )}
            </div>
          )}
          <form className="stack" onSubmit={createArtifact}>
            <h3>创建文本制品</h3>
            <Field label="所属材料 ID">
              <TextInput
                required
                inputMode="numeric"
                value={artifactMaterial}
                onChange={(e) => setArtifactMaterial(e.target.value)}
                placeholder="材料 ID"
              />
            </Field>
            <Field label="制品名称">
              <TextInput
                required
                maxLength={200}
                value={artifactName}
                onChange={(e) => setArtifactName(e.target.value)}
              />
            </Field>
            <Field label="文件名">
              <TextInput
                required
                maxLength={255}
                value={filename}
                onChange={(e) => setFilename(e.target.value)}
              />
            </Field>
            <Field label="文本内容（最大 1 MiB）">
              <TextArea
                required
                rows={4}
                value={content}
                onChange={(e) => setContent(e.target.value)}
              />
            </Field>
            <button
              className="btn primary"
              disabled={
                notice.busy || !validMaterial || !canEdit
              }
            >
              创建制品
            </button>
          </form>
          <ArtifactTransfer
            material={materialID ?? ""}
            artifact={artifactID ?? ""}
            version={version ?? ""}
          />
        </Panel>
      </div>
      <Panel title="制品历史">
        {artifacts.page.items.length ? (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>制品</th>
                  <th>材料</th>
                  <th>版本</th>
                  <th>摘要</th>
                  <th>大小</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {artifacts.page.items.map((a) => (
                  <tr key={`${idOf(a.id)}-${a.version}`}>
                    <td>
                      {a.name}
                      <small>{a.filename}</small>
                    </td>
                    <td>#{idOf(a.material_id)}</td>
                    <td>{a.version}</td>
                    <td>
                      <code>{a.sha256.slice(0, 16)}…</code>
                    </td>
                    <td>{a.byte_length} B</td>
                    <td>
                      <button
                        className="btn"
                        onClick={() => void openArtifact(a)}
                      >
                        打开版本
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Empty>暂无制品版本。</Empty>
        )}
        <Pager
          after={artifactAfter}
          next={artifacts.page.next_after}
          onChange={setArtifactAfter}
        />
      </Panel>
      {notice.message && <Notice>{notice.message}</Notice>}
    </main>
  );
}
function decodeArtifact(value?: string) {
  if (!value) return "";
  try {
    return decodeURIComponent(escape(atob(value)));
  } catch {
    return "该版本不是 UTF-8 文本。可通过固定版本 content 路由读取原始字节。";
  }
}

const kinds: Record<string, string[]> = {
  asset: ["component", "document"],
  exploration: ["goal", "observation", "fact", "hypothesis", "conclusion"],
};
const edgeKinds: Record<string, string[]> = {
  asset: ["depends_on", "contains", "documents"],
  exploration: [
    "supports",
    "contradicts",
    "derives_from",
    "references",
    "addresses",
  ],
};
function GraphPage({
  project,
  api,
  graph,
  navigate,
  params,
  role,
}: ResearchProps & { graph: "asset" | "exploration" }) {
  const [after, setAfter] = useState(params.get("after") || "");
  const kindFilter = params.get("kind") || "all";
  const path = graphPath(project, graph),
    list = useList<Node>(
      `${path}/nodes?limit=50${after ? `&after=${q(after)}` : ""}`,
    ),
    artifacts = useList<Artifact>(
      `${projectPath(project)}/artifacts?limit=100`,
    );
  const [selectedID, setSelectedID] = useState("");
  const nodeID = params.get("node") || selectedID;
  const selectedVersion = params.get("version");
  const detail = useRead<Node>(
    nodeID
      ? `${path}/nodes/${q(nodeID)}${selectedVersion ? `?version=${q(selectedVersion)}` : ""}`
      : null,
  );
  const current = useRead<Node>(
    nodeID && selectedVersion ? `${path}/nodes/${q(nodeID)}` : null,
  );
  const latest = selectedVersion ? current.data : detail.data;
  const edgeAfter = params.get("edge_after") || "";
  const openNode = (
    id: string,
    version: string,
    extra: Record<string, string> = {},
  ) =>
    navigate(graph === "asset" ? "assets" : "exploration", {
      node: id,
      version,
      ...extra,
    });
  const edges = useList<Edge>(
    nodeID
      ? `${path}/nodes/${q(nodeID)}/edges?direction=both&limit=100${edgeAfter ? `&after=${q(edgeAfter)}` : ""}`
      : null,
  );
  const [kind, setKind] = useState(kinds[graph][0]),
    [key, setKey] = useState(""),
    [label, setLabel] = useState(""),
    [artifactID, setArtifactID] = useState(""),
    [artifactVersion, setArtifactVersion] = useState("1");
  const [toID, setToID] = useState(""),
    [toVersion, setToVersion] = useState("1"),
    [edgeKind, setEdgeKind] = useState(edgeKinds[graph][0]);
  const notice = useNotice();
  const selectedArtifact = artifacts.page.items.find(
    (a) => idOf(a.id) === artifactID,
  );
  const canEdit = role === "owner" || role === "editor";
  const visibleNodes = list.page.items.filter(
    (n) => kindFilter === "all" || n.kind === kindFilter,
  );
  const selectedNode = detail.data;
  const canWriteVersion = canEdit && !!latest && !latest.archived &&
    latest.version === selectedNode?.version;
  const sourceMatches = (edge: Edge) =>
    idOf(edge.from_node_id) === nodeID &&
    edge.from_version === selectedNode?.version;
  const versionEdges = edges.page.items.filter(
    (edge) =>
      sourceMatches(edge) ||
      (idOf(edge.to_node_id) === nodeID &&
        edge.to_version === selectedNode?.version),
  );
  const neighbors = versionEdges.slice(0, 14).map((edge) => {
    const forward = sourceMatches(edge);
    return {
      id: edge.id,
      neighbor: idOf(forward ? edge.to_node_id : edge.from_node_id),
      version: forward ? edge.to_version : edge.from_version,
      kind: edge.kind,
      forward,
      label: `关系 ${edge.kind}：${edge.from_node_id} v${edge.from_version} → ${edge.to_node_id} v${edge.to_version}`,
    };
  });
  const neighborNodes = [
    ...new Map(
      neighbors.map((n) => [`${n.neighbor}-${n.version}`, n]),
    ).values(),
  ];
  const graphNodes = [
    ...(selectedNode
      ? [
          {
            id: idOf(selectedNode.id),
            version: selectedNode.version,
            label: selectedNode.label,
            kind: selectedNode.kind,
            selected: true,
          },
        ]
      : []),
    ...neighborNodes.map((n) => ({
      id: n.neighbor,
      version: n.version,
      label: `节点 #${n.neighbor}`,
      kind:
        visibleNodes.find((x) => idOf(x.id) === n.neighbor)?.kind ?? "关联节点",
      selected: false,
    })),
  ].slice(0, 15);
  const positions = graphNodes.map((n, index) => ({
    ...n,
    x:
      index === 0
        ? 320
        : 320 +
          245 *
            Math.cos(
              ((index - 1) * Math.PI * 2) / Math.max(1, graphNodes.length - 1) -
                Math.PI / 2,
            ),
    y:
      index === 0
        ? 145
        : 145 +
          100 *
            Math.sin(
              ((index - 1) * Math.PI * 2) / Math.max(1, graphNodes.length - 1) -
                Math.PI / 2,
            ),
  }));
  const byVersion = new Map(positions.map((n) => [`${n.id}-${n.version}`, n]));
  const create = (e: FormEvent) => {
    e.preventDefault();
    void notice.run(async () => {
      await api.post(`${path}/nodes`, {
        kind,
        key,
        label,
        artifact_id: BigInt(artifactID),
        artifact_version: Number(artifactVersion),
      });
      setKey("");
      setLabel("");
      list.reload();
    }, "节点已创建");
  };
  const update = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const node = detail.data;
    if (!canWriteVersion || !node) return;
    const fields = new FormData(e.currentTarget);
    void notice.run(async () => {
      await api.put(`${path}/nodes/${q(node.id)}`, {
        revision: node.version,
        label: String(fields.get("label")),
        artifact_id: BigInt(String(fields.get("source"))),
        artifact_version: Number(fields.get("sourceVersion")),
      });
      current.reload();
      list.reload();
      openNode(idOf(node.id), String(node.version + 1));
    }, "已新增节点版本");
  };
  const addEdge = (e: FormEvent) => {
    e.preventDefault();
    if (!canWriteVersion || !detail.data) return;
    void notice.run(async () => {
      await api.post(`${path}/nodes/${q(detail.data!.id)}/edges`, {
        from_version: detail.data!.version,
        to_node_id: BigInt(toID),
        to_version: Number(toVersion),
        kind: edgeKind,
      });
      edges.reload();
    }, "关系已记录");
  };
  return (
    <main className="research-page">
      <PageHeader
        title={graph === "asset" ? "资产图" : "探索图"}
        subtitle={
          graph === "asset"
            ? "组件与文档之间的描述性关系。"
            : "目标、观察、事实、假设与结论的来源关系。"
        }
      />
      <div className="grid2">
        <Panel title="图节点">
          <form className="stack" onSubmit={create}>
            <Field label="节点类型">
              <select value={kind} onChange={(e) => setKind(e.target.value)}>
                {kinds[graph].map((k) => (
                  <option key={k}>{k}</option>
                ))}
              </select>
            </Field>
            <Field label="稳定键">
              <TextInput
                required
                maxLength={200}
                value={key}
                onChange={(e) => setKey(e.target.value)}
              />
            </Field>
            <Field label="标签">
              <TextInput
                required
                maxLength={1000}
                value={label}
                onChange={(e) => setLabel(e.target.value)}
              />
            </Field>
            <Field label="来源制品">
              <select
                required
                value={artifactID}
                onChange={(e) => {
                  setArtifactID(e.target.value);
                  setArtifactVersion("1");
                }}
              >
                <option value="">选择制品</option>
                {artifacts.page.items.map((a) => (
                  <option key={idOf(a.id)} value={idOf(a.id)}>
                    #{idOf(a.id)} {a.name}（最新 v{a.version}）
                  </option>
                ))}
              </select>
            </Field>
            <Field label="来源版本">
              <TextInput
                type="number"
                min="1"
                required
                value={artifactVersion}
                onChange={(e) => setArtifactVersion(e.target.value)}
              />
            </Field>
            <button
              className="btn primary"
              disabled={notice.busy || !selectedArtifact || !canEdit}
            >
              创建节点
            </button>
          </form>
          {!canEdit && (
            <p className="muted">
              当前角色为只读；创建节点、版本和关系需要编辑者或所有者。
            </p>
          )}
          <Field label="按本页节点类型筛选">
            <select
              value={kindFilter}
              onChange={(e) => {
                setAfter("");
                navigate(graph === "asset" ? "assets" : "exploration", {
                  ...(nodeID ? { node: nodeID } : {}),
                  ...(selectedVersion ? { version: selectedVersion } : {}),
                  ...(e.target.value !== "all" ? { kind: e.target.value } : {}),
                });
              }}
            >
              <option value="all">全部类型</option>
              {kinds[graph].map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          </Field>
          <p className="muted">
            类型筛选只作用于当前 API 页（最多 50 个节点）；翻页顺序按节点 ID
            升序。
          </p>
          {visibleNodes.length ? (
            <div className="record-list">
              {visibleNodes.map((n) => (
                <button
                  className={`record ${idOf(n.id) === nodeID ? "selected" : ""}`}
                  key={idOf(n.id)}
                  onClick={() => {
                    setSelectedID(idOf(n.id));
                    openNode(
                      idOf(n.id),
                      String(n.version),
                      kindFilter !== "all" ? { kind: kindFilter } : {},
                    );
                  }}
                >
                  <strong>{n.label}</strong>
                  <small>
                    {n.kind} · #{idOf(n.id)} · v{n.version}
                  </small>
                </button>
              ))}
            </div>
          ) : (
            <Empty>当前页没有匹配类型的节点。</Empty>
          )}
          <Pager
            after={after}
            next={list.page.next_after}
            onChange={(cursor) => {
              setAfter(cursor);
              navigate(graph === "asset" ? "assets" : "exploration", {
                ...(nodeID ? { node: nodeID } : {}),
                ...(selectedVersion ? { version: selectedVersion } : {}),
                ...(kindFilter !== "all" ? { kind: kindFilter } : {}),
                ...(cursor ? { after: cursor } : {}),
              });
            }}
          />
        </Panel>
        <Panel
          title={
            detail.data
              ? `${detail.data.label} · v${detail.data.version}`
              : "节点详情与关系"
          }
        >
          {detail.data ? (
            <>
              <div className="detail">
                <div className="stack">
                  <Badge>{detail.data.kind}</Badge>
                  <p>
                    固定来源：制品 #{idOf(detail.data.artifact_id)} / v
                    {detail.data.artifact_version}
                  </p>
                  <button
                    className="btn"
                    onClick={() =>
                      navigate("materials", {
                        artifact: idOf(detail.data!.artifact_id),
                        version: String(detail.data!.artifact_version),
                      })
                    }
                  >
                    查看来源版本
                  </button>
                  <div className="toolbar" aria-label="节点版本历史">
                    <button
                      className="btn"
                      disabled={detail.data.version <= 1}
                      onClick={() =>
                        openNode(nodeID, String(detail.data!.version - 1))
                      }
                    >
                      上一版本
                    </button>
                    <button
                      className="btn"
                      disabled={
                        !latest || detail.data.version >= latest.version
                      }
                      onClick={() =>
                        openNode(nodeID, String(detail.data!.version + 1))
                      }
                    >
                      下一版本
                    </button>
                  </div>
                  {current.error && <p role="alert">{current.error}</p>}
                </div>
                {canWriteVersion ? (
                  <form
                    key={`${nodeID}-${detail.data.version}`}
                    className="stack"
                    onSubmit={update}
                  >
                    <Field label="新增版本标签">
                      <TextInput
                        required
                        maxLength={1000}
                        name="label"
                        defaultValue={detail.data.label}
                      />
                    </Field>
                    <Field label="改版来源制品 ID">
                      <TextInput
                        inputMode="numeric"
                        name="source"
                        required
                        defaultValue={String(detail.data.artifact_id)}
                      />
                    </Field>
                    <Field label="改版来源版本">
                      <TextInput
                        type="number"
                        min="1"
                        name="sourceVersion"
                        required
                        defaultValue={detail.data.artifact_version}
                      />
                    </Field>
                    <button className="btn primary" disabled={notice.busy}>
                      保存为新版本
                    </button>
                  </form>
                ) : (
                  <p className="muted">此版本可作为历史记录查看。</p>
                )}
              </div>
              <section
                aria-label={
                  graph === "asset" ? "资产图邻接视图" : "探索图邻接视图"
                }
              >
                <h3>{graph === "asset" ? "资产邻接图" : "探索邻接图"}</h3>
                <p className="muted">
                  本页最多绘制 14
                  条属于所选版本的关系。点击节点可查看固定版本，关系表可继续翻页。
                </p>
                <svg
                  viewBox="0 0 640 290"
                  role="img"
                  aria-label={`${graph === "asset" ? "资产" : "探索"}图，中心节点及邻接关系`}
                  style={{ width: "100%", minHeight: 220 }}
                >
                  <defs>
                    <marker
                      id="research-arrow"
                      markerWidth="8"
                      markerHeight="8"
                      refX="7"
                      refY="3"
                      orient="auto"
                    >
                      <path d="M0,0 L0,6 L8,3 z" fill="currentColor" />
                    </marker>
                  </defs>
                  {neighbors.map((edge) => {
                    const center = positions[0];
                    const neighbor = byVersion.get(
                      `${edge.neighbor}-${edge.version}`,
                    );
                    if (!center || !neighbor) return null;
                    const [start, end] = edge.forward
                      ? [center, neighbor]
                      : [neighbor, center];
                    const distance = Math.hypot(
                      end.x - start.x,
                      end.y - start.y,
                    );
                    if (!distance) return null;
                    const dx = (end.x - start.x) / distance;
                    const dy = (end.y - start.y) / distance;
                    const startRadius = start.selected ? 27 : 21;
                    const endRadius = (end.selected ? 27 : 21) + 3;
                    return (
                      <g
                        key={idOf(edge.id)}
                        role="img"
                        aria-label={edge.label}
                        className={
                          graph === "asset" ? "asset-edge" : "exploration-edge"
                        }
                      >
                        <title>{edge.label}</title>
                        <line
                          x1={start.x + dx * startRadius}
                          y1={start.y + dy * startRadius}
                          x2={end.x - dx * endRadius}
                          y2={end.y - dy * endRadius}
                          stroke="currentColor"
                          strokeWidth="2"
                          markerEnd="url(#research-arrow)"
                        />
                      </g>
                    );
                  })}
                  {positions.map((n) => (
                    <g
                      key={`${n.id}-${n.version}`}
                      role="button"
                      tabIndex={0}
                      aria-label={`查看 ${n.label}，节点 ${n.id}，版本 ${n.version}`}
                      onClick={() => openNode(n.id, String(n.version))}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          openNode(n.id, String(n.version));
                        }
                      }}
                      style={{ cursor: "pointer" }}
                    >
                      <circle
                        cx={n.x}
                        cy={n.y}
                        r={n.selected ? 27 : 21}
                        fill={n.selected ? "#3758a6" : "#edf1fa"}
                        stroke={n.selected ? "#263f7b" : "#8295c2"}
                        strokeWidth="2"
                      />
                      <text
                        x={n.x}
                        y={n.y + 4}
                        textAnchor="middle"
                        fill={n.selected ? "white" : "#24304a"}
                      >
                        {n.id}
                      </text>
                      <text x={n.x} y={n.y + 39} textAnchor="middle">
                        {n.kind}
                      </text>
                    </g>
                  ))}
                </svg>
                <div className="record-list" aria-label="图中节点链接">
                  {positions.map((n) => (
                    <button
                      className="record"
                      key={`${n.id}-${n.version}`}
                      onClick={() => openNode(n.id, String(n.version))}
                    >
                      {n.label} · #{n.id} v{n.version}
                    </button>
                  ))}
                </div>
              </section>
              <form className="toolbar" onSubmit={addEdge}>
                <Field label="目标节点 ID">
                  <TextInput
                    required
                    inputMode="numeric"
                    value={toID}
                    onChange={(e) => setToID(e.target.value)}
                  />
                </Field>
                <Field label="目标版本">
                  <TextInput
                    required
                    type="number"
                    min="1"
                    value={toVersion}
                    onChange={(e) => setToVersion(e.target.value)}
                  />
                </Field>
                <Field label="关系">
                  <select
                    value={edgeKind}
                    onChange={(e) => setEdgeKind(e.target.value)}
                  >
                    {edgeKinds[graph].map((k) => (
                      <option key={k}>{k}</option>
                    ))}
                  </select>
                </Field>
                <button
                  className="btn primary"
                  disabled={notice.busy || !canWriteVersion}
                >
                  添加固定关系
                </button>
              </form>
              {versionEdges.length ? (
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>关系</th>
                        <th>起点版本</th>
                        <th>终点版本</th>
                        <th>关系 ID</th>
                      </tr>
                    </thead>
                    <tbody>
                      {versionEdges.map((e) => (
                        <tr key={idOf(e.id)}>
                          <td>{e.kind}</td>
                          <td>
                            <button
                              className="btn"
                              onClick={() =>
                                openNode(
                                  idOf(e.from_node_id),
                                  String(e.from_version),
                                )
                              }
                            >
                              #{idOf(e.from_node_id)} v{e.from_version}
                            </button>
                          </td>
                          <td>
                            <button
                              className="btn"
                              onClick={() =>
                                openNode(
                                  idOf(e.to_node_id),
                                  String(e.to_version),
                                )
                              }
                            >
                              #{idOf(e.to_node_id)} v{e.to_version}
                            </button>
                          </td>
                          <td>{idOf(e.id)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <Empty>当前关系页没有引用所选版本的边。</Empty>
              )}
              <Pager
                after={edgeAfter}
                next={edges.page.next_after}
                onChange={(cursor) =>
                  navigate(graph === "asset" ? "assets" : "exploration", {
                    node: nodeID,
                    ...(selectedVersion ? { version: selectedVersion } : {}),
                    ...(kindFilter !== "all" ? { kind: kindFilter } : {}),
                    ...(cursor ? { edge_after: cursor } : {}),
                  })
                }
              />
            </>
          ) : (
            <Empty>选择一个节点查看来源、历史版本及关系。</Empty>
          )}
        </Panel>
      </div>
      {notice.message && <Notice>{notice.message}</Notice>}
    </main>
  );
}

function Findings({ project, api, params, navigate, role }: ResearchProps) {
  const [findingAfter, setFindingAfter] = useState(""),
    [linkAfter, setLinkAfter] = useState("");
  const base = projectPath(project),
    list = useList<Finding>(
      `${base}/findings?limit=50${findingAfter ? `&after=${q(findingAfter)}` : ""}`,
    ),
    links = useList<Link>(
      `${base}/evidence-links?limit=50${linkAfter ? `&after=${q(linkAfter)}` : ""}`,
    ),
    graphNodes = useList<Node>(
      `${graphPath(project, "exploration")}/nodes?limit=100`,
    );
  const selectedID = params.get("id"),
    selectedFinding = useRead<Finding>(
      selectedID ? `${base}/findings/${q(selectedID)}` : null,
    );
  const [goalID, setGoalID] = useState(""),
    [goalVersion, setGoalVersion] = useState("1"),
    [conclusionID, setConclusionID] = useState(""),
    [conclusionVersion, setConclusionVersion] = useState("1");
  const [evidenceID, setEvidenceID] = useState(""),
    [observationID, setObservationID] = useState(""),
    [observationVersion, setObservationVersion] = useState("1");
  const [materialID, setMaterialID] = useState(""),
    [evidenceNote, setEvidenceNote] = useState("");
  const materials = useList<Material>(`${base}/materials?limit=100`);
  const notice = useNotice();
  const canEdit = role === "owner" || role === "editor";
  const createFinding = (e: FormEvent) => {
    e.preventDefault();
    void notice.run(async () => {
      await api.post(`${base}/findings`, {
        goal_id: BigInt(goalID),
        goal_version: Number(goalVersion),
        conclusion_id: BigInt(conclusionID),
        conclusion_version: Number(conclusionVersion),
      });
      list.reload();
    }, "候选发现已创建");
  };
  const createLink = (e: FormEvent) => {
    e.preventDefault();
    void notice.run(async () => {
      await api.post(`${base}/evidence-links`, {
        evidence_id: BigInt(evidenceID),
        observation_id: BigInt(observationID),
        observation_version: Number(observationVersion),
      });
      links.reload();
    }, "证据关联已创建");
  };
  const createEvidence = (e: FormEvent) => {
    e.preventDefault();
    void notice.run(async () => {
      const result = (await api.post(`${base}/evidence`, {
        material_id: BigInt(materialID),
        note: evidenceNote,
      })) as { id: string | number };
      setEvidenceID(idOf(result.id));
      setEvidenceNote("");
    }, "证据记录已创建，可直接用于关联");
  };
  const goals = graphNodes.page.items.filter((n) => n.kind === "goal"),
    conclusions = graphNodes.page.items.filter((n) => n.kind === "conclusion"),
    observations = graphNodes.page.items.filter(
      (n) => n.kind === "observation",
    );
  return (
    <main className="research-page">
      <PageHeader
        title="发现与证据"
        subtitle="候选发现引用固定版本的目标和结论；证据关联把证据材料连到固定版本观察。"
      />
      <div className="grid2">
        <Panel title="建立候选发现">
          <form className="stack" onSubmit={createFinding}>
            <NodeSelect
              label="目标"
              items={goals}
              value={goalID}
              onChange={setGoalID}
            />
            <Field label="目标版本">
              <TextInput
                type="number"
                min="1"
                value={goalVersion}
                onChange={(e) => setGoalVersion(e.target.value)}
              />
            </Field>
            <NodeSelect
              label="结论"
              items={conclusions}
              value={conclusionID}
              onChange={setConclusionID}
            />
            <Field label="结论版本">
              <TextInput
                type="number"
                min="1"
                value={conclusionVersion}
                onChange={(e) => setConclusionVersion(e.target.value)}
              />
            </Field>
            <button
              className="btn primary"
              disabled={notice.busy || !goalID || !conclusionID || !canEdit}
            >
              创建候选
            </button>
          </form>
          {!canEdit && (
            <p className="muted">创建候选和证据关联需要编辑者或所有者。</p>
          )}
        </Panel>
        <Panel title="关联证据与观察">
          <form className="stack" onSubmit={createEvidence}>
            <Field label="来源材料">
              <select
                required
                value={materialID}
                onChange={(e) => setMaterialID(e.target.value)}
              >
                <option value="">选择材料</option>
                {materials.page.items.map((m) => (
                  <option key={idOf(m.id)} value={idOf(m.id)}>
                    #{idOf(m.id)} · {m.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="证据说明">
              <TextInput
                required
                value={evidenceNote}
                onChange={(e) => setEvidenceNote(e.target.value)}
              />
            </Field>
            <button
              className="btn"
              disabled={notice.busy || !materialID || !canEdit}
            >
              从材料创建证据记录
            </button>
          </form>
          <form className="stack" onSubmit={createLink}>
            <Field label="证据 ID">
              <TextInput
                required
                inputMode="numeric"
                value={evidenceID}
                onChange={(e) => setEvidenceID(e.target.value)}
              />
            </Field>
            <NodeSelect
              label="观察节点"
              items={observations}
              value={observationID}
              onChange={setObservationID}
            />
            <Field label="观察版本">
              <TextInput
                type="number"
                min="1"
                value={observationVersion}
                onChange={(e) => setObservationVersion(e.target.value)}
              />
            </Field>
            <button
              className="btn primary"
              disabled={
                notice.busy || !observationID || !evidenceID || !canEdit
              }
            >
              添加证据关联
            </button>
          </form>
          <p className="muted">
            证据 ID 指项目 evidence 记录；关联一旦建立会记录在历史中。
          </p>
        </Panel>
      </div>
      <div className="grid2">
        <Panel title="候选发现">
          {list.page.items.length ? (
            <div className="record-list">
              {list.page.items.map((f) => (
                <button
                  className="record"
                  key={idOf(f.id)}
                  onClick={() => navigate("findings", { id: idOf(f.id) })}
                >
                  <strong>
                    发现 #{idOf(f.id)} · 修订 {f.revision}
                  </strong>
                  <small>
                    目标 #{idOf(f.goal_id)} v{f.goal_version} → 结论 #
                    {idOf(f.conclusion_id)} v{f.conclusion_version}
                  </small>
                  <AgentAssessmentStatus assessment={f.agent_assessment} />
                </button>
              ))}
            </div>
          ) : (
            <Empty>尚无候选发现。</Empty>
          )}
          <Pager
            after={findingAfter}
            next={list.page.next_after}
            onChange={setFindingAfter}
          />
          {selectedFinding.data && (
            <div className="detail">
              <h3>
                发现 #{selectedID} ·{" "}
                {selectedFinding.data.status || "candidate"}
              </h3>
              <p>修订 {selectedFinding.data.revision}</p>
              <AgentAssessmentStatus assessment={selectedFinding.data.agent_assessment} />
              <button
                className="btn"
                onClick={() =>
                  navigate("exploration", {
                    node: idOf(selectedFinding.data!.goal_id),
                    version: String(selectedFinding.data!.goal_version),
                    kind: "goal",
                  })
                }
              >
                查看目标 #{idOf(selectedFinding.data.goal_id)} v
                {selectedFinding.data.goal_version}
              </button>
              <button
                className="btn"
                onClick={() =>
                  navigate("exploration", {
                    node: idOf(selectedFinding.data!.conclusion_id),
                    version: String(selectedFinding.data!.conclusion_version),
                    kind: "conclusion",
                  })
                }
              >
                查看结论 #{idOf(selectedFinding.data.conclusion_id)} v
                {selectedFinding.data.conclusion_version}
              </button>
              <button
                className="btn"
                onClick={() =>
                  navigate("reviews", { id: idOf(selectedFinding.data!.id) })
                }
              >
                打开复核与验收
              </button>
            </div>
          )}
        </Panel>
        <Panel title="证据关联">
          {links.page.items.length ? (
            <div className="record-list">
              {links.page.items.map((l) => (
                <button
                  className="record"
                  key={idOf(l.id)}
                  onClick={() =>
                    navigate("exploration", {
                      node: idOf(l.observation_id),
                      version: String(l.observation_version),
                    })
                  }
                >
                  <strong>
                    关联 #{idOf(l.id)} · 证据 #{idOf(l.evidence_id)}
                  </strong>
                  <small>
                    打开观察 #{idOf(l.observation_id)} v{l.observation_version}
                  </small>
                </button>
              ))}
            </div>
          ) : (
            <Empty>尚无证据关联。</Empty>
          )}
          <Pager
            after={linkAfter}
            next={links.page.next_after}
            onChange={setLinkAfter}
          />
        </Panel>
      </div>
      {notice.message && <Notice>{notice.message}</Notice>}
    </main>
  );
}
function NodeSelect({
  label,
  items,
  value,
  onChange,
}: {
  label: string;
  items: Node[];
  value: string;
  onChange: (v: string) => void;
}) {
  return (
    <Field label={label}>
      <select required value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">选择节点</option>
        {items.map((n) => (
          <option key={idOf(n.id)} value={idOf(n.id)}>
            #{idOf(n.id)} v{n.version} · {n.label}
          </option>
        ))}
      </select>
    </Field>
  );
}

function Reviews({ project, api, params, navigate, role }: ResearchProps) {
  const base = projectPath(project),
    findingID = params.get("id");
  const findings = useList<Finding>(`${base}/findings?limit=50`);
  const chosen = findingID || idOf(findings.page.items[0]?.id);
  const finding = useRead<Finding>(
    chosen ? `${base}/findings/${q(chosen)}` : null,
  );
  const reviews = useList<Review>(
    chosen ? `${base}/findings/${q(chosen)}/reviews?limit=100` : null,
  );
  const acceptances = useList<Acceptance>(
    chosen ? `${base}/findings/${q(chosen)}/acceptances?limit=100` : null,
  );
  const sets = useList<EvidenceSet>(
    chosen ? `${base}/findings/${q(chosen)}/evidence-sets?limit=100` : null,
  );
  const links = useList<Link>(`${base}/evidence-links?limit=100`);
  const [status, setStatus] = useState("confirmed"),
    [linkID, setLinkID] = useState(""),
    [setVersion, setSetVersion] = useState(""),
    [rationale, setRationale] = useState(""),
    [edgeID, setEdgeID] = useState("");
  const [decisionReview, setDecisionReview] = useState(
      params.get("review") || "",
    ),
    [decisionRationale, setDecisionRationale] = useState("");
  const [selectedLink, setSelectedLink] = useState("");
  const notice = useNotice();
  const canReview = role === "owner",
    canEdit = role === "owner" || role === "editor";
  const readyForReview =
    !(setVersion && linkID) &&
    (status === "insufficient" || Boolean(setVersion || linkID));
  const makeSet = (e: FormEvent) => {
    e.preventDefault();
    if (!finding.data) return;
    void notice.run(async () => {
      await api.post(`${base}/findings/${q(chosen)}/evidence-sets`, {
        revision: finding.data!.revision,
        items: [
          {
            link_id: BigInt(selectedLink),
            edge_id: BigInt(edgeID),
          },
        ],
      });
      sets.reload();
      finding.reload();
    }, "证据集合已提交");
  };
  const review = (e: FormEvent) => {
    e.preventDefault();
    if (!finding.data) return;
    void notice.run(async () => {
      await api.post(`${base}/findings/${q(chosen)}/reviews`, {
        revision: finding.data!.revision,
        status,
        link_id: linkID ? BigInt(linkID) : null,
        evidence_set_version: setVersion ? Number(setVersion) : null,
        rationale,
      });
      setRationale("");
      reviews.reload();
      finding.reload();
    }, "人工复核已记录");
  };
  const accept = (e: FormEvent) => {
    e.preventDefault();
    if (!finding.data) return;
    void notice.run(async () => {
      await api.post(`${base}/findings/${q(chosen)}/acceptances`, {
        revision: finding.data!.revision,
        review_id: BigInt(decisionReview),
        rationale: decisionRationale,
      });
      setDecisionRationale("");
      acceptances.reload();
    }, "验收决定已记录");
  };
  return (
    <main className="research-page">
      <PageHeader
        title="人工复核与验收"
        subtitle="复核和验收均追加历史记录；旧记录保留，当前有效状态由服务端计算。"
      />
      <div className="grid2">
        <Panel title="选择候选发现">
          <select
            aria-label="候选发现"
            value={chosen}
            onChange={(e) => {
              setDecisionReview("");
              setLinkID("");
              setSetVersion("");
              navigate("reviews", { id: e.target.value });
            }}
          >
            <option value="">选择候选</option>
            {findings.page.items.map((f) => (
              <option value={idOf(f.id)} key={idOf(f.id)}>
                #{idOf(f.id)} · rev {f.revision}
              </option>
            ))}
          </select>
          {finding.data && (
            <div className="detail">
              <Badge tone="info">
                候选 #{chosen} / 修订 {finding.data.revision}
              </Badge>
              <p>
                目标 #{idOf(finding.data.goal_id)} v{finding.data.goal_version}{" "}
                · 结论 #{idOf(finding.data.conclusion_id)} v
                {finding.data.conclusion_version}
              </p>
            </div>
          )}
        </Panel>
        <Panel title="提交证据集合">
          <form className="stack" onSubmit={makeSet}>
            <Field label="选取证据关联">
              <select
                value={selectedLink}
                onChange={(e) => setSelectedLink(e.target.value)}
              >
                <option value="">选择关联</option>
                {links.page.items.map((l) => (
                  <option key={idOf(l.id)} value={idOf(l.id)}>
                    关联 #{idOf(l.id)} · 证据 #{idOf(l.evidence_id)} → 观察 #
                    {idOf(l.observation_id)} v{l.observation_version}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="指向当前结论的支持/反驳关系 ID">
              <TextInput
                required
                inputMode="numeric"
                value={edgeID}
                onChange={(e) => setEdgeID(e.target.value)}
                placeholder="在探索图关系列表中查看 ID"
              />
            </Field>
            <p className="muted">
              关系必须从选中关联的观察版本指向本候选的结论版本，并标记为
              supports 或 contradicts。
            </p>
            <button
              className="btn primary"
              disabled={
                notice.busy ||
                !finding.data ||
                !selectedLink ||
                !edgeID ||
                !canEdit
              }
            >
              提交集合
            </button>
          </form>
          {sets.page.items.length > 0 && (
            <div className="record-list">
              {sets.page.items.map((s) => (
                <div className="record" key={s.version}>
                  <div className="toolbar">
                    <strong>证据集合 v{s.version}</strong>
                    {s.current && <Badge tone="success">当前集合</Badge>}
                  </div>
                  <small>{s.items.length} 条引用</small>
                  <div className="record-list">
                    {s.items.map((item) => (
                      <span key={`${idOf(item.link_id)}-${idOf(item.edge_id)}`}>
                        关联 #{idOf(item.link_id)} · 关系 #{idOf(item.edge_id)}
                      </span>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )}
        </Panel>
      </div>
      <div className="grid2">
        <Panel title="记录人工复核">
          <form className="stack" onSubmit={review}>
            <Field label="复核状态">
              <select
                value={status}
                onChange={(e) => setStatus(e.target.value)}
              >
                {["confirmed", "refuted", "insufficient"].map((x) => (
                  <option key={x}>{x}</option>
                ))}
              </select>
            </Field>
            <Field label="单条证据关联 ID（可选）">
              <TextInput
                inputMode="numeric"
                value={linkID}
                onChange={(e) => setLinkID(e.target.value)}
              />
            </Field>
            <Field label="证据集合版本（可选）">
              <TextInput
                type="number"
                min="1"
                value={setVersion}
                onChange={(e) => setSetVersion(e.target.value)}
              />
            </Field>
            <Field label="复核理由">
              <TextArea
                required
                rows={3}
                value={rationale}
                onChange={(e) => setRationale(e.target.value)}
              />
            </Field>
            <button
              className="btn primary"
              disabled={
                notice.busy || !finding.data || !canReview || !readyForReview
              }
            >
              记录复核
            </button>
          </form>
          {!canReview && (
            <p className="muted">人工复核和验收由项目所有者提交。</p>
          )}
        </Panel>
        <Panel title="验收候选">
          <form className="stack" onSubmit={accept}>
            <Field label="本候选当前修订的确认复核">
              <select
                required
                value={decisionReview}
                onChange={(e) => setDecisionReview(e.target.value)}
              >
                <option value="">选择确认复核</option>
                {reviews.page.items
                  .filter(
                    (r) =>
                      r.status === "confirmed" &&
                      r.revision === finding.data?.revision,
                  )
                  .map((r) => (
                    <option key={idOf(r.id)} value={idOf(r.id)}>
                      #{idOf(r.id)} · {r.status} · rev {r.revision}
                    </option>
                  ))}
              </select>
            </Field>
            <Field label="验收理由">
              <TextArea
                required
                rows={3}
                value={decisionRationale}
                onChange={(e) => setDecisionRationale(e.target.value)}
              />
            </Field>
            <button
              className="btn primary"
              disabled={
                notice.busy || !finding.data || !decisionReview || !canReview
              }
            >
              记录验收
            </button>
          </form>
        </Panel>
      </div>
      <div className="grid2">
        <ReviewHistory
          items={reviews.page.items.map((r) => ({
            ...r,
            current: r.revision === finding.data?.revision,
          }))}
          links={links.page.items}
          sets={sets.page.items}
          navigate={navigate}
        />
        <AcceptanceHistory
          items={acceptances.page.items}
          reviews={reviews.page.items}
          navigate={navigate}
          findingID={chosen}
          selectReview={setDecisionReview}
        />
      </div>
      {notice.message && <Notice>{notice.message}</Notice>}
    </main>
  );
}
type ReviewHistoryItem = Review & { current: boolean };
function ReviewHistory({
  items,
  links,
  sets,
  navigate,
}: {
  items: ReviewHistoryItem[];
  links: Link[];
  sets: EvidenceSet[];
  navigate: ResearchProps["navigate"];
}) {
  return (
    <Panel title="复核历史">
      {items.length ? (
        <div className="record-list">
          {items.map((r) => {
            const sourceLinks = r.link_id
              ? links.filter((l) => idOf(l.id) === idOf(r.link_id))
              : (
                  sets.find((s) => s.version === r.evidence_set_version)
                    ?.items ?? []
                )
                  .map((i) => links.find((l) => idOf(l.id) === idOf(i.link_id)))
                  .filter((l): l is Link => Boolean(l));
            return (
              <article className="record" key={idOf(r.id)}>
                <div className="toolbar">
                  <strong>
                    复核 #{idOf(r.id)} · {r.status}
                  </strong>
                  <Badge tone={r.current ? "success" : "muted"}>
                    {r.current ? "当前修订" : "历史记录"}
                  </Badge>
                </div>
                <small>
                  {r.actor} · {r.recorded_at} · 修订 {r.revision}
                </small>
                <p>{r.rationale}</p>
                <p className="muted">
                  证据集合：{r.evidence_set_version ?? "单条证据"} · 关系 ID：
                  {idOf(r.edge_id) || "无"}
                </p>
                {sourceLinks.map((l) => (
                  <button
                    className="btn"
                    key={idOf(l.id)}
                    onClick={() =>
                      navigate("exploration", {
                        node: idOf(l.observation_id),
                        version: String(l.observation_version),
                      })
                    }
                  >
                    追溯关联 #{idOf(l.id)} · 观察 #{idOf(l.observation_id)} v
                    {l.observation_version}
                  </button>
                ))}
              </article>
            );
          })}
        </div>
      ) : (
        <Empty>暂无复核记录。</Empty>
      )}
    </Panel>
  );
}
function AcceptanceHistory({
  items,
  reviews,
  navigate,
  findingID,
  selectReview,
}: {
  items: Acceptance[];
  reviews: Review[];
  navigate: ResearchProps["navigate"];
  findingID: string;
  selectReview: (id: string) => void;
}) {
  return (
    <Panel title="验收历史">
      {items.length ? (
        <div className="record-list">
          {items.map((a) => {
            const review = reviews.find(
              (r) => idOf(r.id) === idOf(a.review_id),
            );
            return (
              <article className="record" key={idOf(a.id)}>
                <div className="toolbar">
                  <strong>验收 #{idOf(a.id)}</strong>
                  <Badge tone={a.current ? "success" : "muted"}>
                    {a.current ? "当前有效" : "历史记录"}
                  </Badge>
                </div>
                <small>
                  {a.actor} · {a.recorded_at}
                </small>
                <p>{a.rationale}</p>
                <button
                  className="btn"
                  onClick={() =>
                    navigate("exploration", {
                      node: idOf(a.goal_id),
                      version: String(a.goal_version),
                      kind: "goal",
                    })
                  }
                >
                  查看目标 #{idOf(a.goal_id)} v{a.goal_version}
                </button>
                <button
                  className="btn"
                  onClick={() => {
                    selectReview(idOf(a.review_id));
                    navigate("reviews", {
                      id: findingID,
                      review: idOf(a.review_id),
                    });
                  }}
                >
                  查看确认复核 #{idOf(a.review_id)}
                  {review ? ` · ${review.actor} · ${review.status}` : ""}
                </button>
              </article>
            );
          })}
        </div>
      ) : (
        <Empty>暂无验收记录。</Empty>
      )}
    </Panel>
  );
}

export default function ResearchPages() {
  const wb = useWorkbench();
  const page = wb.page || "materials";
  if (!wb.project) return <Empty>请先选择项目，再打开研究工作台。</Empty>;
  switch (page) {
    case "materials":
      return (
        <Materials
          project={wb.project}
          api={wb.api}
          params={wb.params}
          navigate={wb.navigate}
          role={wb.role}
        />
      );
    case "assets":
      return (
        <GraphPage
          project={wb.project}
          api={wb.api}
          graph="asset"
          navigate={wb.navigate}
          params={wb.params}
          role={wb.role}
        />
      );
    case "exploration":
      return (
        <GraphPage
          project={wb.project}
          api={wb.api}
          graph="exploration"
          navigate={wb.navigate}
          params={wb.params}
          role={wb.role}
        />
      );
    case "findings":
      return (
        <Findings
          project={wb.project}
          api={wb.api}
          params={wb.params}
          navigate={wb.navigate}
          role={wb.role}
        />
      );
    case "reviews":
      return (
        <Reviews
          project={wb.project}
          api={wb.api}
          params={wb.params}
          navigate={wb.navigate}
          role={wb.role}
        />
      );
    default:
      return <Empty>未知研究页面：{page}</Empty>;
  }
}
