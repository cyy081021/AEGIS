import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Badge, useRead, useWorkbench } from "./shared";

export const fixedArtifactPreviewMax = 16384;
const decimal = /^[1-9]\d*$/;
const offsetPattern = /^(0|[1-9]\d*)$/;
const digestPattern = /^[0-9a-f]{64}$/i;
const maxOffset = 1n << 60n;
const utf8Overlap = 3n;
const firstPageBytes = BigInt(fixedArtifactPreviewMax) - utf8Overlap;
const pageBytes = firstPageBytes - utf8Overlap;

type ID = string | number;
type Range = {
  project_id: ID;
  integrity_basis: string;
  artifact_id: ID;
  version: ID;
  offset: ID;
  end: ID;
  byte_length: ID;
  representation: string;
  source_representation: string;
  sha256: string;
  excerpt_sha256: string;
  content_base64: string;
};
export function validArtifactPreviewLimit(value: string) {
  return decimal.test(value) && Number(value) <= fixedArtifactPreviewMax;
}

export function artifactRangePath(project: string, state: URLSearchParams) {
  const id = state.get("artifact") ?? "";
  const version = state.get("version") ?? "";
  const offset = state.get("offset") ?? "0";
  const limit = state.get("limit") ?? "4096";
  if (!decimal.test(project) || !decimal.test(id) || !decimal.test(version) ||
      !offsetPattern.test(offset) || BigInt(offset) > maxOffset || !validArtifactPreviewLimit(limit)) return null;
  return "/projects/" + project + "/artifacts/" + id + "/versions/" + version +
    "/range?" + new URLSearchParams({ offset, limit }).toString();
}

function nonnegativeInteger(value: unknown) {
  if (typeof value !== "string" && (typeof value !== "number" || !Number.isSafeInteger(value))) return null;
  const text = String(value);
  return offsetPattern.test(text) ? BigInt(text) : null;
}

function isDigest(value: unknown): value is string {
  return typeof value === "string" && digestPattern.test(value);
}

export async function matchesPreviewDigest(subtle: SubtleCrypto, bytes: Uint8Array<ArrayBuffer>, expected: string) {
  const digest = await subtle.digest("SHA-256", bytes);
  const hex = Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, "0")).join("");
  return hex === expected.toLowerCase();
}

function verifiedRange(data: Range, project: string, params: URLSearchParams, expectedSha256?: string) {
  const offset = BigInt(params.get("offset") ?? "0");
  const limit = BigInt(params.get("limit") ?? "4096");
  const length = nonnegativeInteger(data.byte_length);
  const end = nonnegativeInteger(data.end);
  if (nonnegativeInteger(data.project_id)?.toString() !== project ||
      nonnegativeInteger(data.artifact_id)?.toString() !== params.get("artifact") ||
      nonnegativeInteger(data.version)?.toString() !== params.get("version") || nonnegativeInteger(data.offset) !== offset ||
      data.integrity_basis !== "registered_sha256" ||
      !isDigest(data.sha256) || !isDigest(data.excerpt_sha256) ||
      (expectedSha256 !== undefined && data.sha256.toLowerCase() !== expectedSha256.toLowerCase()) ||
      length === null || end === null || offset > length) return null;
  const expectedEnd = offset + limit < length ? offset + limit : length;
  const original = offset === 0n && end === length;
  if (end !== expectedEnd || data.representation !== (original ? "original" : "excerpt") ||
      (original && data.excerpt_sha256.toLowerCase() !== data.sha256.toLowerCase())) return null;
  const size = Number(end - offset);
  // The Go endpoint encodes []byte as padded base64. Check before decoding.
  if (typeof data.content_base64 !== "string" || data.content_base64.length !== 4 * Math.ceil(size / 3)) return null;
  try {
    const bytes = Uint8Array.from(atob(data.content_base64), (char) => char.charCodeAt(0));
    return bytes.length === size ? { ...data, bytes, length, identity: Symbol() } : null;
  } catch {
    return null;
  }
}

function decodeUtf8(bytes: Uint8Array, checkControls = false) {
  try {
    const text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: checkControls }).decode(bytes);
    if (text.includes("\0")) return null;
    if (checkControls) {
      for (const char of text) {
        const code = char.charCodeAt(0);
        if ((code < 32 && char !== "\t" && char !== "\n" && char !== "\r") || (code >= 127 && code <= 159)) return null;
      }
    }
    return text;
  } catch {
    return null;
  }
}

// Pages own characters by their leading byte. The fetched overlap includes up to
// three bytes on either side, enough to prove which bytes complete a character.
export function decodeArtifactPage(bytes: Uint8Array, start: number, end: number) {
  const continuation = (index: number) => (bytes[index] & 0xc0) === 0x80;
  let from = start;
  if (start > 0 && continuation(start)) {
    let lead = start - 1;
    while (lead >= 0 && continuation(lead)) lead--;
    while (from < bytes.length && continuation(from)) from++;
    if (lead < 0 || decodeUtf8(bytes.subarray(lead, from)) === null) return null;
  }
  let to = Math.min(end, bytes.length);
  while (to < bytes.length && continuation(to)) to++;
  return decodeUtf8(bytes.subarray(from, to), true);
}

export function artifactPreviewWindow(page: bigint) {
  if (page === 0n) return { start: 0n, end: firstPageBytes, offset: 0n };
  const start = firstPageBytes + (page - 1n) * pageBytes;
  return { start, end: start + pageBytes, offset: start - utf8Overlap };
}

export function useFixedArtifactRange(params: URLSearchParams, expectedSha256?: string) {
  const { project, api, epoch } = useWorkbench();
  const path = expectedSha256 === undefined || isDigest(expectedSha256)
    ? artifactRangePath(project, params)
    : null;
  const result = useRead<Range>(path, "private");
  // useRead marks same-path refreshes as loading in an effect. Hide the old
  // result in the initiating render as well as throughout that fetch.
  const [previous, setPrevious] = useState({ api, epoch, data: null as Range | null });
  const scopeChanged = previous.api !== api || previous.epoch !== epoch;
  if (scopeChanged) setPrevious({ api, epoch, data: result.data });
  const refreshing = Boolean(path && (scopeChanged || (previous.data && previous.data === result.data)));
  const pending = result.loading || refreshing;
  const raw = path && !pending && !result.error ? result.data : null;
  const query = params.toString();
  const page = useMemo(() => raw && verifiedRange(raw, project, new URLSearchParams(query), expectedSha256),
    [raw, project, query, expectedSha256]);
  // Bind the local digest to this exact response. Never display a prior
  // page while a new read or an authorization refresh is in flight.
  const subtle = typeof window === "undefined" ? undefined : window.crypto?.subtle;
  const [checked, setChecked] = useState<{ identity: symbol; matches: boolean }>();
  useEffect(() => {
    if (!page || !subtle) return;
    let active = true;
    matchesPreviewDigest(subtle, page.bytes, page.excerpt_sha256).then((matches) => {
      if (active) setChecked({ identity: page.identity, matches });
    }).catch(() => {
      if (active) setChecked({ identity: page.identity, matches: false });
    });
    return () => { active = false; };
  }, [page, subtle]);
  const loading = pending || Boolean(page && subtle && checked?.identity !== page.identity);
  const invalidContent = page && checked?.identity === page.identity && !checked.matches;
  return {
    path,
    data: loading || invalidContent ? null : page,
    locallyChecked: Boolean(page && checked?.identity === page.identity && checked.matches),
    invalidContent: Boolean(invalidContent),
    loading,
    error: result.error || (!path && params.has("artifact") ? "制品、版本、摘要或字节范围无效。"
      : invalidContent ? "内容校验失败，已隐藏这段预览。请重新读取固定版本。"
      : raw && !page ? "返回的内容与请求的固定制品不符。" : ""),
    reload: () => {
      setPrevious({ api, epoch, data: result.data });
      result.reload();
    },
  };
}

export function FixedArtifactRangeResult({
  range,
  allowLocalVerification = false,
  pageWindow,
  renderOriginal,
}: {
  range: ReturnType<typeof useFixedArtifactRange>;
  allowLocalVerification?: boolean;
  pageWindow?: { start: number; end: number };
  renderOriginal?: (text: string) => ReactNode;
}) {
  const { project, role, navigate } = useWorkbench();
  const data = range.data;
  const text = data && (pageWindow
    ? decodeArtifactPage(data.bytes, pageWindow.start, pageWindow.end)
    : decodeUtf8(data.bytes));
  const metadata = data && <>
    <p>制品 #{data.artifact_id} v{data.version} · {pageWindow ? "取回字节" : "字节"} [{data.offset}, {data.end}) / {data.byte_length} · {data.source_representation}</p>
    <dl className="research-workbench-digests">
      <dt>原件 SHA-256</dt><dd><code>{data.sha256}</code></dd>
      <dt>本次字节 SHA-256</dt><dd><code>{data.excerpt_sha256}</code></dd>
    </dl>
  </>;
  return <>
    {range.loading && <p role="status">正在核验并读取固定版本…</p>}
    {range.error && <p role="alert">{range.error}</p>}
    {range.invalidContent && <button type="button" onClick={range.reload}>重新读取固定版本</button>}
    {data && <section className="stack" aria-label={range.locallyChecked ? "核验后的制品字节" : "服务端返回的制品字节"}>
      {!range.locallyChecked && <small>本机无法复算摘要，当前只核对了服务端返回的版本与摘要记录。</small>}
      {!(renderOriginal && data.representation === "original") && <p>
        <Badge>{data.representation === "original" ? "完整内容" : "有界片段"}</Badge>
        {pageWindow && <> 固定版本 v{data.version} · 原件共 {data.byte_length} 字节</>}
      </p>}
      {!pageWindow && metadata}
      {text === null ? <p>当前字节范围不能完整解码为 UTF-8 或包含非文本控制字节，可下载原件。</p> :
        renderOriginal && data.representation === "original" ? renderOriginal(text) :
        text.length ? <pre key={String(data.offset)} className="research-body" tabIndex={0} dir="auto">{text}</pre> :
        <p>{pageWindow && data.bytes.length ? "本页字节都属于上一页中的跨页字符。" : "当前字节范围为空。"}</p>}
      {pageWindow && <details>
        <summary>核对原件摘要和取回范围</summary>
        {metadata}
      </details>}
      <a href={"/v1/projects/" + project + "/artifacts/" + data.artifact_id + "/versions/" + data.version + "/content"} download>
        下载固定原件
      </a>
      {allowLocalVerification && (role === "owner" || role === "editor") && <button type="button" onClick={() => navigate("executions", {
        artifact: String(data.artifact_id), version: String(data.version), expected: data.sha256,
      })}>打开本机摘要校验</button>}
    </section>}
  </>;
}

type FixedArtifact = { id: ID; version: ID; sha256: string };
type PreviewProps = { artifact: FixedArtifact; renderOriginal?: (text: string) => ReactNode };

export function FixedArtifactPreview({ artifact, renderOriginal }: PreviewProps) {
  const { actor, project, role, epoch, privateReadEpoch } = useWorkbench();
  const key = JSON.stringify([actor, project, role, epoch, privateReadEpoch, artifact.id, artifact.version, artifact.sha256]);
  return <PagedArtifactPreview key={key} artifact={artifact} renderOriginal={renderOriginal} />;
}

function PagedArtifactPreview({ artifact, renderOriginal }: PreviewProps) {
  const [page, setPage] = useState(0n);
  const { start, end, offset } = artifactPreviewWindow(page);
  const params = new URLSearchParams({
    artifact: String(artifact.id),
    version: String(artifact.version),
    offset: String(offset),
    limit: String(fixedArtifactPreviewMax),
  });
  const range = useFixedArtifactRange(params, artifact.sha256 ?? "");
  const length = range.data?.length;
  const pages = length === undefined ? null : length <= BigInt(fixedArtifactPreviewMax)
    ? 1n
    : (length - firstPageBytes - 1n) / pageBytes + 2n;
  const pageWindow = { start: Number(start - offset), end: pages === 1n ? fixedArtifactPreviewMax : Number(end - offset) };
  return <>
    <FixedArtifactRangeResult range={range} pageWindow={pageWindow} renderOriginal={renderOriginal} />
    {(page > 0n || (pages !== null && pages > 1n)) && <div className="toolbar" aria-label="固定原文翻页">
      <button type="button" disabled={page === 0n || range.loading} onClick={() => setPage(page - 1n)}>上一页</button>
      <span aria-live="polite">第 {String(page + 1n)}{pages !== null && <> / {String(pages)}</>} 页</span>
      <button type="button" disabled={pages === null || page + 1n >= pages} onClick={() => setPage(page + 1n)}>下一页</button>
      <small>跨页字符保留在其起始页。</small>
    </div>}
  </>;
}
