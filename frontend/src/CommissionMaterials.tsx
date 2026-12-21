import { useCallback, useEffect, useRef, useState } from "react";
import { useWorkbench, type RowPage } from "./shared";
import {
  attachmentName, checkedAttachmentIssue, groupCommissionMaterials, selectAttachment, selectBody,
  selectSourceArchiveAttachment, updateSelection,
  type AttachmentCheck, type MaterialView, type SelectedInput,
} from "./commissionSelection";
import "./commission-inputs.css";

type Props = {
  selection: SelectedInput[];
  onChange: (selection: SelectedInput[]) => void;
  limit: number;
  byteLimit?: number;
  disabled: boolean;
  sourceArchive?: boolean;
};

// A chosen version is an immutable selection object. A replacement never
// inherits another version's result, even if an older request finishes late.
export function useAttachmentIssue(selection: SelectedInput[], enabled: boolean) {
  const { api, project } = useWorkbench();
  const [checked, setChecked] = useState(new Map<SelectedInput, string>());
  useEffect(() => {
    if (!enabled) return;
    const pending = selection.filter((item) => item.kind === "artifact" && !checked.has(item));
    if (!pending.length) return;
    const request = new AbortController();
    async function checkVersions() {
      const results = new Map<SelectedInput, string>();
      for (const item of selection) {
        if (item.kind !== "artifact") continue;
        const previous = checked.get(item);
        if (previous !== undefined) {
          results.set(item, previous);
          continue;
        }
        const path = `/projects/${project}/research-commissions/materials/${item.material}/artifacts/${item.artifact}/versions/${item.version}`;
        try {
          const result = await api.get<AttachmentCheck>(path, request.signal);
          results.set(item, checkedAttachmentIssue(item, result));
        } catch {
          results.set(item, "未能核对文本格式，请移除后重新选择。");
        }
        if (request.signal.aborted) return;
      }
      setChecked(results);
    }
    void checkVersions();
    return () => request.abort();
  }, [api, project, selection, enabled, checked]);

  if (!enabled) return "";
  for (const item of selection) {
    if (item.kind !== "artifact") continue;
    const issue = checked.get(item) ?? "正在核对所选版本的文本格式…";
    if (issue) return `${item.label} · v${item.version}　${issue}`;
  }
  return "";
}

export function CommissionMaterials({ selection, onChange, limit, byteLimit, disabled, sourceArchive = false }: Props) {
  const { api, project } = useWorkbench();
  const [query, setQuery] = useState("");
  const [applied, setApplied] = useState("");
  const [page, setPage] = useState<RowPage<MaterialView>>({ items: [], next_after: null });
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);
  const load = useCallback(async (search: string, after: string | number | null = null) => {
    pending.current?.abort();
    const request = new AbortController();
    pending.current = request;
    setLoading(true);
    setError("");
    if (after == null) {
      setApplied(search);
      setPage({ items: [], next_after: null });
    }
    const params = new URLSearchParams({ limit: "50" });
    if (after != null) params.set("after", String(after));
    if (search) params.set("q", search);
    try {
      const data = await api.get<RowPage<MaterialView>>(
        `/projects/${project}/research-commissions/materials?${params}`, request.signal,
      );
      if (request.signal.aborted) return;
      setPage((prev) => after == null ? data : { ...data, items: [...prev.items, ...data.items] });
    } catch (err) {
      if (!request.signal.aborted) setError(err instanceof Error ? err.message : "读取材料失败");
    } finally {
      if (!request.signal.aborted) setLoading(false);
    }
  }, [api, project]);

  useEffect(() => {
    void load("");
    return () => pending.current?.abort();
  }, [load]);

  const { ordinary, related } = groupCommissionMaterials(page.items);
  const chosen = new Map(selection.map((input) => [input.key, input]));
  const visible = new Set(page.items.map((material) => String(material.material_id)));
  const hidden = selection.filter((input) => !visible.has(input.material)).length;
  function select(input: SelectedInput) {
    onChange(updateSelection(selection, input.key, input));
  }
  function remove(key: string) {
    onChange(updateSelection(selection, key));
  }
  function choose(input: SelectedInput) {
    // A commission-mode switch clears the selection, and source mode is one
    // archive snapshot only. Replace rather than accumulating attachments.
    if (sourceArchive) onChange([input]);
    else select(input);
  }

  function renderMaterial(material: MaterialView) {
    const body = selectBody(material);
    return (
      <li key={material.material_id}>
        <strong>{material.name}</strong>
        {!sourceArchive && material.body_bytes > 0 && (
          <label className="commission-tick">
            <input type="checkbox" checked={chosen.has(body.key)} disabled={disabled}
              onChange={(event) => event.target.checked ? select(body) : remove(body.key)} />
            <span>材料正文 · {material.body_bytes} 字节</span>
          </label>
        )}
        {!sourceArchive && material.body_bytes === 0 && material.attachments.length === 0 && <small>该材料没有可选输入。</small>}
        {sourceArchive && material.attachments.length === 0 && <small>该材料没有可作为源码快照的附件。</small>}
        {material.attachments.map((file) => {
          const key = material.material_id + "/" + file.artifact_id;
          const entry = chosen.get(key);
          const version = entry && entry.kind !== "body" ? entry.version : String(file.latest_version);
          const available = file.versions.some((v) => String(v.version) === version);
          const matches = applied && file.versions.length > 1
            ? file.versions.filter((v) => v.filename?.toLowerCase().includes(applied.toLowerCase())) : [];
          if (!sourceArchive && file.same_as_body && !entry) {
            return <small key={key}>{file.name} 与正文为同一份固定内容，勾选正文即可。</small>;
          }
          return (
            <div key={key} className="commission-file">
              <label className="commission-tick">
                <input type="checkbox" checked={Boolean(entry)} disabled={disabled || (!entry && !available)}
                  onChange={(event) => event.target.checked
                    ? choose(sourceArchive
                      ? selectSourceArchiveAttachment(material, file, version)
                      : selectAttachment(material, file, version)) : remove(key)} />
                <span>{sourceArchive ? "源码快照" : "附件"} · {attachmentName(file, version)}</span>
              </label>
              {matches.length > 0 && (
                <div className="commission-editions">
                  <small>文件名匹配</small>
                  {matches.map((v) => {
                    const selected = entry && version === String(v.version);
                    return <button type="button" key={v.version} disabled={disabled || selected}
                      onClick={() => select(selectAttachment(material, file, v.version))}>
                      {selected ? "已选" : "选用"} v{v.version} · {v.filename}
                    </button>;
                  })}
                </div>
              )}
              {entry && (
                <label>
                  固定版本
                  <select value={version} disabled={disabled}
                    onChange={(event) => choose(sourceArchive
                    ? selectSourceArchiveAttachment(material, file, event.target.value)
                    : selectAttachment(material, file, event.target.value))}>
                    {!available && <option disabled value={version}>v{version} 不在当前清单内</option>}
                    {file.versions.map((v) => (
                      <option key={v.version} value={String(v.version)}>
                        v{v.version}{v.filename ? " · " + v.filename : ""} · {v.byte_length} 字节
                        {String(v.version) === String(file.latest_version) ? "（最新）" : ""}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              {!available && <small>未找到该版本，请核对材料。</small>}
            </div>
          );
        })}
      </li>
    );
  }

  return (
    <fieldset className="commission-picker">
      <legend>{sourceArchive ? "完整源码快照" : "工作区域和资料"}</legend>
      {byteLimit != null && !sourceArchive && <p>当前只读分析接受 UTF-8 文本，每项最多 {byteLimit} 字节。实际可读总量还取决于模型容量和运行限制。</p>}
      {sourceArchive && <p>选择一个 ZIP 附件作为完整源码快照。提交时核对归档；模型按需查询文件列表、搜索和读取，不自动发送整包。</p>}
      <div className="commission-search">
        <label>
          按名称搜索材料、附件或各版本文件名
          <input type="search" value={query} onChange={(event) => setQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                event.preventDefault();
                void load(query.trim());
              }
            }} />
        </label>
        <button type="button" onClick={() => void load(query.trim())}>搜索</button>
        <button type="button" onClick={() => { setQuery(""); void load(""); }}>清除</button>
      </div>
      {error && <p role="alert">{error}</p>}
      {page.items.length === 0 && !loading && !error && <p>没有符合条件的材料。</p>}
      {ordinary.length > 0 && (
        <ul className="commission-options" aria-label="可选材料">{ordinary.map(renderMaterial)}</ul>
      )}
      {related.length > 0 && (
        <details className="commission-related-materials">
          <summary>委托资料（{related.length} 项）</summary>
          <p>委托简报正文含授权范围文字。选作本次输入不会扩大本次授权范围。</p>
          <ul className="commission-options" aria-label="委托资料">{related.map(renderMaterial)}</ul>
        </details>
      )}
      {loading && <p role="status">正在读取可选材料…</p>}
      {page.next_after != null && (
        <button type="button" disabled={loading} onClick={() => void load(applied, page.next_after)}>
          加载更多材料
        </button>
      )}
      <div className="commission-chosen">
        <strong aria-live="polite">已选择 {selection.length} 项{sourceArchive ? "源码快照" : "研究输入"}，最多 {limit} 项</strong>
        {hidden > 0 && <p>其中 {hidden} 项不在当前搜索结果中，提交时仍会包含。</p>}
        {selection.length > limit && <p role="alert">请移除 {selection.length - limit} 项后再提交。</p>}
        {selection.length > 0 ? (
          <ul aria-label="本次委托选定的资料">
            {selection.map((input) => (
              <li key={input.key}>
                <div>
                  <span>{input.label}{(input.kind === "artifact" || input.kind === "source_archive") && " · v" + input.version}</span>
                  {input.kind === "source_archive" && <small className="commission-material-kind">完整源码快照</small>}
                  {input.commissionBrief && <small className="commission-material-kind">委托资料</small>}
                  <details>
                    <summary>{input.bytes} 字节 · 核对摘要</summary>
                    <code>SHA-256 {input.sha256}</code>
                  </details>
                </div>
                <button type="button" aria-label={"移除 " + input.label} disabled={disabled}
                  onClick={() => remove(input.key)}>移除</button>
              </li>
            ))}
          </ul>
        ) : <p>{sourceArchive ? "请勾选本次允许查询的一个源码 ZIP 附件。" : "请勾选本次允许读取的正文或附件。"}搜索和翻页不会改变选择。</p>}
      </div>
    </fieldset>
  );
}
