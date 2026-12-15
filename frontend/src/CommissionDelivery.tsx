import { useState } from "react";
import { FixedArtifactPreview, fixedArtifactPreviewMax, useFixedArtifactRange } from "./FixedArtifactPreview";
import type { Brief, Delivery } from "./ResearchReviewReads";
import { Badge } from "./shared";
import "./commission-delivery.css";

type Limits = { inputs: number; calls: string; executions: string };

export function CoverageNotice({ inputs, calls, executions }: Limits) {
  if (inputs < 1 || !/^[1-9]\d*$/.test(calls) || !/^[1-9]\d*$/.test(executions)) return null;
  // Each material-read action needs a model decision and room for a follow-up.
  const maximum = Math.min(inputs, Number(executions), Number(calls) - 1);
  return (
    <div className="commission-notice" role="status" data-limited={maximum < inputs}>
      <strong>{maximum < inputs
        ? `已选 ${inputs} 项，当前上限最多允许读取 ${maximum} 项。`
        : `已选 ${inputs} 项，次数上限允许逐项读取。`}</strong>
      <p>本次每次执行可读一项，并需保留后续模型调用。实际覆盖还取决于时间和研究过程。
        {maximum < inputs && "有材料可能未读，可保留当前限制或调整选择。"}
        提交不会自动增加额度。</p>
    </div>
  );
}

function indices(values: number[]) {
  return values.map((value) => "#" + value).join("、");
}

type Input = Delivery["inputs"][number];
type Draft = NonNullable<Brief["draft"]>;
type QuoteCheck = NonNullable<Input["quote_checks"]>[number];

function matchingOriginal(
  source: Draft["sources"][number] | undefined,
  inputs: Input[],
  field: "final_indices" | "cited_indices",
) {
  if (source?.kind !== "artifact" || !source.excerpt_sha256) return undefined;
  return inputs.find((input) => input[field]?.includes(source.citation_index) &&
    String(input.artifact.id) === String(source.id) &&
    String(input.artifact.version) === String(source.version) &&
    source.excerpt_sha256?.toLowerCase() === input.artifact.sha256?.toLowerCase());
}

function MaterialPreview({ item, citation, missing = false }: { item: Input; citation?: number; missing?: boolean }) {
  const [open, setOpen] = useState(false);
  const label = item.label || item.name;
  const ref = item.artifact;
  return <details className="commission-preview" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary aria-label={citation === undefined && !missing ? "查看固定原文 " + label : undefined}>
      {missing ? <>核对 {label} · v{ref.version}</> :
        citation === undefined ? "查看固定原文" : <>#{citation} · {label} · v{ref.version}</>}
    </summary>
    {open && <FixedArtifactPreview artifact={ref} />}
  </details>;
}

function MissingOriginals({ items }: { items: Input[] }) {
  const [expanded, setExpanded] = useState(false);
  const labels = items.slice(0, 3).map((item) => item.label || item.name);
  return <details className="commission-gap" onToggle={(event) => setExpanded(event.currentTarget.open)}>
    <summary>
      核对末轮缺少的 {items.length} 项原文
      <span dir="auto">{labels.join("、")}{items.length > labels.length && `，另有 ${items.length - labels.length} 项`}</span>
    </summary>
    {expanded && <>
      <p>下列原文未在最后一次模型请求中匹配到。这里只供复核，查看不会补发给模型，也不会改变原答复或读取记录。</p>
      {items.map((item) => <MaterialPreview
        key={JSON.stringify([item.name, item.artifact.id, item.artifact.version, item.artifact.sha256])}
        item={item} missing />)}
    </>}
  </details>;
}

const contextCharacters = 48;
const contextBytes = contextCharacters * 4;
const quoteStatus: Record<QuoteCheck["match"], string> = {
  unique: "原文有一处完全相同的文字",
  absent: "原文中未找到连续相同的文字",
  multiple: "原文有多处相同文字，无法唯一定位",
  unavailable: "未能核对该版本的原文",
};

function quoteWindow(check: QuoteCheck) {
  const bounds = check.range;
  if (check.match !== "unique" || !bounds) return null;
  const { start, end } = bounds;
  if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) || start < 0 || end <= start ||
      end > Number.MAX_SAFE_INTEGER - contextBytes) return null;
  const offset = Math.max(0, start - contextBytes);
  const limit = end + contextBytes - offset;
  if (limit > fixedArtifactPreviewMax || new TextEncoder().encode(check.text).length !== end - start) return null;
  return { start, end, offset, limit };
}

type QuoteWindow = NonNullable<ReturnType<typeof quoteWindow>>;
type ArtifactRange = NonNullable<ReturnType<typeof useFixedArtifactRange>["data"]>;

function quoteContext(data: ArtifactRange, bounds: QuoteWindow, expected: string) {
  if (!("source_kind" in data) || data.source_kind !== "artifact" || data.source_representation !== "original_bytes") return null;
  const { bytes, length } = data;
  const start = bounds.start - bounds.offset;
  const end = bounds.end - bounds.offset;
  if (end > bytes.length) return null;
  const atEnd = BigInt(data.end) === length;
  let first = 0;
  if (bounds.offset > 0) {
    // The transport window may start inside one UTF-8 character.
    while (first < start && (bytes[first] & 0xc0) === 0x80) first++;
    if (first > 3) return null;
  }
  try {
    const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
    const before = Array.from(decoder.decode(bytes.subarray(first, start)));
    const text = decoder.decode(bytes.subarray(start, end));
    // Streaming decode omits a final partial character only at the transport edge.
    const after = Array.from(decoder.decode(bytes.subarray(end), { stream: !atEnd }));
    if (text !== expected) return null;
    for (const char of [...before, ...text, ...after]) {
      const code = char.charCodeAt(0);
      if ((code < 32 && char !== "\t" && char !== "\n" && char !== "\r") ||
          (code >= 127 && code <= 159) || /[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/u.test(char)) return null;
    }
    return {
      before: (bounds.offset > 0 || before.length > contextCharacters ? "…" : "") + before.slice(-contextCharacters).join(""),
      text,
      after: after.slice(0, contextCharacters).join("") + (!atEnd || after.length > contextCharacters ? "…" : ""),
    };
  } catch {
    return null;
  }
}

export function QuoteContext({ artifact, text, bounds }: { artifact: Input["artifact"]; text: string; bounds: QuoteWindow }) {
  const params = new URLSearchParams({
    artifact: String(artifact.id),
    version: String(artifact.version),
    offset: String(bounds.offset),
    limit: String(bounds.limit),
  });
  const range = useFixedArtifactRange(params, artifact.sha256);
  const context = range.data && !range.error && quoteContext(range.data, bounds, text);
  return <div className="commission-quote-context">
    {range.loading && !range.error && <small role="status">正在读取固定原文片段…</small>}
    {range.error && <small role="alert">{range.error} 请展开该引用查看固定原文。</small>}
    {range.data && !range.error && !context && <small>取回的固定原文未能核实引句位置，请展开该引用查看原文。</small>}
    {context && <>
      <small>引句字节 [{bounds.start}, {bounds.end})
        {!range.locallyChecked && " · 本机无法复算片段摘要，当前依据服务端核验和返回文字。"}</small>
      <pre className="research-body" dir="auto" tabIndex={0}>{context.before}<mark>{context.text}</mark>{context.after}</pre>
    </>}
  </div>;
}

function QuoteCheckResult({ item, check }: { item: Input; check: QuoteCheck }) {
  const [open, setOpen] = useState(false);
  const bounds = quoteWindow(check);
  return <li className="commission-quote">
    <small>引句 <bdi>「{check.text}」</bdi> · {quoteStatus[check.match]}</small>
    {bounds ? <details className="commission-preview" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>查看引句上下文</summary>
      {open && <QuoteContext artifact={item.artifact} text={check.text} bounds={bounds} />}
    </details> : check.match === "unique" && <small>无法在片段中定位，请展开该引用查看固定原文。</small>}
  </li>;
}

function QuoteChecks({ item, checks }: { item: Input; checks: QuoteCheck[] }) {
  if (!checks.length) return null;
  return <ul className="commission-quotes" aria-label="引句核对">
    {checks.map((check, index) => <QuoteCheckResult
      key={JSON.stringify([item.artifact.id, item.artifact.version, item.artifact.sha256, check, index])}
      item={item} check={check} />)}
  </ul>;
}

// Only the server can relate an output to the selected input through its
// execution receipt. A shared label or a matching excerpt is insufficient.
function matchingReadOutput(source: Draft["sources"][number] | undefined, inputs: Input[]) {
  if (source?.kind !== "execution_output" || source.output?.role !== "stdout" ||
      source.output.ordinal !== 0 || !/^[1-9]\d*$/.test(source.output.execution_id) ||
      source.representation !== "original_excerpt" || String(source.range?.start) !== "0" ||
      !(Number(source.range?.end) > 0) || !source.excerpt_sha256 || !/^[a-f0-9]{64}$/i.test(source.excerpt_sha256)) return;
  const item = inputs.find((input) => input.cited_output_indices?.includes(source.citation_index) &&
    input.observations?.length && source.role === "read_" + input.name + "-stdout");
  if (item) return { item, output: { id: source.id, version: source.version, sha256: source.excerpt_sha256 } };
}

// The reader's truncated flag describes its input limit. The excerpt has
// its own limit, so measure the text actually present in the output.
export function ReadOutputText({ text, inputDigest }: { text: string; inputDigest: string }) {
  const raw = <pre className="research-body" tabIndex={0} dir="auto">{text}</pre>;
  let record: { sha256?: string; excerpt?: string; truncated?: boolean; bytes?: number; binary?: boolean } | null;
  try {
    record = JSON.parse(text);
  } catch {
    return raw;
  }
  if (!record || record.sha256 !== inputDigest || record.truncated !== false || record.binary ||
      typeof record.excerpt !== "string" || !record.excerpt || typeof record.bytes !== "number" ||
      !Number.isSafeInteger(record.bytes)) return raw;
  const length = new TextEncoder().encode(record.excerpt).length;
  if (length > record.bytes) return raw;
  return <>
    <p><strong>摘录 {length} / {record.bytes} 字节</strong>
      {length < record.bytes ? " · 这份引用未包含完整原文，请核对遗漏部分。" : " · 字节数与输入相同。"}</p>
    <blockquote className="research-body" dir="auto" tabIndex={0}>{record.excerpt}</blockquote>
    <details>
      <summary>查看工具输出原文</summary>
      {raw}
    </details>
  </>;
}

function ReadOutputPreview({ item, output, citation }: {
  item: Input;
  output: Input["artifact"];
  citation: number;
}) {
  const [open, setOpen] = useState(false);
  return <details className="commission-preview" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>#{citation} · {item.label || item.name} · 工具输出</summary>
    {open && <>
      <small>答复引用了工具输出 #{output.id} v{output.version}，其中可能只有摘录。</small>
      <FixedArtifactPreview artifact={output} renderOriginal={(text) =>
        <ReadOutputText text={text} inputDigest={item.artifact.sha256} />} />
      <p>对照读取时的固定原文 v{item.artifact.version}</p>
      <MaterialPreview item={item} />
    </>}
  </details>;
}

function measuredOutput(source: Draft["sources"][number] | undefined, actions: Brief["recorded_actions"]) {
  if (source?.kind !== "execution_output" || !source.output || source.output.role !== "stdout" ||
      source.output.ordinal !== 0 || source.representation !== "original_excerpt" || !source.excerpt_sha256) return undefined;
  return actions?.find((a) => a.state === "observed" && a.measurement?.output_index === source.citation_index &&
    source.role === a.control + "-stdout" && String(a.execution_id) === String(source.output?.execution_id) &&
    String(a.artifact_id) === String(source.id) && String(a.artifact_version) === String(source.version) &&
    a.sha256 === source.excerpt_sha256)?.measurement;
}

function CheckTextNumbers({ draft, inputs, markers, actions }: {
  draft: Draft; inputs: Input[]; markers: string[]; actions: Brief["recorded_actions"];
}) {
  // Only offer originals already verified for this run. Never convert a
  // number in model prose to an artifact ID or a registered citation.
  const matches = draft.sources?.flatMap((source) => {
    if (!markers.includes("#" + source.citation_index) || draft.stop_source_indices?.includes(source.citation_index) ||
        source.representation !== "original_excerpt" || String(source.range?.start) !== "0" ||
        !(Number(source.range?.end) > 0)) return [];
    const item = matchingOriginal(source, inputs, "final_indices");
    return item ? [<MaterialPreview key={source.citation_index} item={item} citation={source.citation_index} />] : [];
  });
  const outputs = draft.sources?.flatMap((source) => {
    const ref = measuredOutput(source, actions);
    if (!ref?.has_closing_list || ref.output_referenced || !markers.includes("#" + source.citation_index) ||
        draft.stop_source_indices?.includes(source.citation_index)) return [];
    return [<p key={source.citation_index}>同号实测输出 #{source.citation_index} 来自{ref.label}，仅供对照，未补入正式引用。</p>];
  });
  return <section className="commission-notice" data-limited="true" aria-label="核对正文编号">
    <strong>请核对正文编号</strong>
    <p>{markers.join("、")} 出现在答复文字中，未列入收尾引用。这些数字也可能是业务编号。</p>
    {outputs}
    {Boolean(matches?.length) && <>
      <p>以下是末轮送达的同号原文，仅供对照。</p>
      {matches}
    </>}
  </section>;
}

// Derive the notice and the individual previews from exactly the same bindings.
// An unlisted marker, reader output or mismatched edition cannot add a match.
function answerSources(draft: Draft, inputs: Input[], missing: number[], actions: Brief["recorded_actions"]) {
  return Array.from(new Set(draft.stop_source_indices)).map((index) => {
    const source = missing.includes(index) ? undefined : draft.sources?.find((entry) => entry.citation_index === index);
    const item = matchingOriginal(source, inputs, "cited_indices");
    const checks = item?.quote_checks?.filter((check) => check.citation_index === index) ?? [];
    return { index, source, item, checks, read: matchingReadOutput(source, inputs), measurement: measuredOutput(source, actions) };
  });
}

function AnswerSources({ entries }: { entries: ReturnType<typeof answerSources> }) {
  if (!entries.length) return <small>没有可核对的收尾引用编号</small>;
  return <section aria-label="答复引用">
    <h4>答复引用 · {indices(entries.map((entry) => entry.index))}</h4>
    <ul className="commission-citations">
      {entries.map(({ index, source, item, checks, read, measurement }) => {
        if (read) return <li key={index}><ReadOutputPreview {...read} citation={index} /></li>;
        if (measurement?.output_referenced) return <li key={index}>
          <small>#{index} · {measurement.label} · 实测输出{measurement.input_index ? `（样本 #${measurement.input_index}）` : ""}</small>
        </li>;
        const kind = source?.kind === "observation" ? "观察"
          : source?.kind === "execution_output" ? "工具输出"
          : source?.kind === "material" ? "材料记录"
          : source?.kind === "artifact" ? "原文未匹配 · 制品" : source?.kind;
        return <li key={index}>
          {item ? <>
            <MaterialPreview item={item} citation={index} />
            <QuoteChecks item={item} checks={checks} />
          </> :
            <small>#{index} · {source
              ? <>{kind} #{source.id} v{source.version}</>
              : "来源未匹配"}</small>}
        </li>;
      })}
    </ul>
  </section>;
}

export function CommissionDelivery({ brief, children }: { brief: Brief; children?: React.ReactNode }) {
  const delivery = brief.delivery;
  if (!delivery) return null;
  const { inputs, read_count: read, include_originals: includeOriginals } = delivery;
  const draft = brief.run.state === "finished" ? brief.draft : null;
  const summary = draft?.summary;
  const hasSummary = Boolean(summary?.trim());
  const citations = draft?.stop_source_indices;
  const unread = includeOriginals ? [] : inputs.filter((item) => !item.observations?.length);
  const undelivered = draft ? inputs.filter((item) => !item.final_indices?.length) : [];
  const cited = inputs.filter((item) => item.cited_indices?.length).length;
  const viaReader = inputs.filter((item) => item.cited_output_indices?.length).length;
  const missingCitations = draft ? delivery.missing_citations ?? [] : [];
  const interrupted = (brief.run.state === "blocked" || brief.run.state === "unknown") &&
    inputs.some((item) => item.interrupted_request);
  const unlisted = draft ? delivery.unlisted_markers ?? [] : [];
  const references = draft && hasSummary ? answerSources(draft, inputs, missingCitations, brief.recorded_actions) : [];
  const quotes = references.flatMap((entry) => entry.checks);
  const unlocated = quotes.filter((check) => !quoteWindow(check)).length;
  const check = delivery.local_check;
  const measured = check?.without_result && check.samples - check.without_result.length;
  const paired = check?.paired_samples;
  const coverageGap = undelivered.length > 0 || (check
    ? measured !== check.samples || paired !== measured
    : !includeOriginals && read < inputs.length);
  const limited = coverageGap || !hasSummary || !citations?.length ||
    missingCitations.length > 0 || unlisted.length > 0 || unlocated > 0 || delivery.bound_decisions < delivery.question_count;
  return (
    <section className="commission-delivery" aria-label="委托回答与材料覆盖">
      {draft && <section className="commission-basis" aria-label="答复依据范围">
        <strong>末轮原文送达 {inputs.length - undelivered.length} / {inputs.length}</strong>
        {" · "}<strong>{citations == null ? "无收尾引用清单" : `答复直接引用 ${cited} / ${inputs.length}`}</strong>
        {citations && viaReader > 0 && <p>答复引用了 {viaReader} 项材料的读取输出。{cited > 0 && "两项计数可包含同一份材料。"}</p>}
        {undelivered.length > 0 && <MissingOriginals items={undelivered} />}
        <small>按本次提交的材料项计。引用工具输出或观察不计入直接引用。</small>
        {check && measured != null && <p>
          <strong>已实测 {measured} / {check.samples} 项样本</strong>。
          {measured > 0 && (paired == null
            ? "尚未核实样本和输出是否成对引用。"
            : <>其中 {paired} 项同时引用了样本和对应输出。{paired < measured && "部分实测依据未成对引用，请核对这些结果是否影响判断。"}</>)}
        </p>}
        {quotes.length > 0 && <p className="commission-quote-note" data-limited={unlocated > 0}>
          <strong>{quotes.length} 处引句{unlocated ? `中有 ${unlocated} 处无法直接定位` : "可定位到原文"}</strong>
          {" · "}仅比对连续文字。请结合前后文判断原文能否支持答复。
        </p>}
      </section>}
      {draft && hasSummary && <>
        <div className="commission-reply">
          <h3>模型答复（待核实）</h3>
          <p dir="auto">{summary}</p>
        </div>
        {unlisted.length > 0 && <CheckTextNumbers draft={draft} inputs={inputs} markers={unlisted} actions={brief.recorded_actions} />}
        <AnswerSources entries={references} />
      </>}
      {children}
      <div className="commission-notice" data-limited={limited}>
        <strong>{delivery.answer}</strong>
        {delivery.correction_note && <p><strong>格式更正　</strong>{delivery.correction_note}</p>}
        <p>{delivery.next}</p>
        {missingCitations.length > 0 && (
          <p role="alert">收尾中未匹配送达清单的编号 · {indices(missingCitations)}</p>
        )}
      </div>
      {delivery.authorization_scope ? (
        <details className="commission-scope">
          <summary>核对委托人填写的授权范围</summary>
          <p dir="auto">{delivery.authorization_scope}</p>
          <small>本次操作受固定输入和工具授权限制。文字要求由模型理解，系统未逐条强制执行。</small>
        </details>
      ) : (
        <p className="commission-gap">未能从原始委托核实授权范围，请核对原始记录。</p>
      )}
      <h3>本次提交的研究输入</h3>
      {includeOriginals ? <>
        <p>已请求随首轮附上固定原文。</p>
        {!draft && <p>{interrupted ? "只有中止请求的输入记录，没有可核对的答复引用。" : "暂无收尾记录，末轮送达与引用尚待核对。"}</p>}
        <p><strong>工具读取回执 {read} / {inputs.length}</strong></p>
      </> : check ? <>
        <p><strong>单独读取原文 {read} / {inputs.length} 项</strong>。实测也可送达样本原文，两种操作分开计数。</p>
      </> : <>
        <p><strong>{read} / {inputs.length}</strong> 项有成功的读取回执
          {read < inputs.length && <span className="commission-gap"> · {inputs.length - read} 项缺少成功回执</span>}
        </p>
        {unread.length > 0 && !draft && <p className="commission-gap">
          缺少成功读取回执：{unread.map((item) => item.label || item.name).join("、")}
        </p>}
      </>}
      <ul className="commission-inputs">
        {inputs.map((item) => (
          <li key={item.name}>
            <div>
              <strong>{item.label || item.name}</strong> · v{item.artifact.version}
            </div>
            <div>
              {item.observations?.length
                ? <><Badge>{includeOriginals ? "工具读取成功" : "已读取"}</Badge><small>观察 #{item.observations.join("、#")}</small></>
                : includeOriginals
                  ? <small>{draft && item.final_indices?.length ? "随附原文，无需另行读取" :
                    interrupted && item.interrupted_request ? "已选随附，未另行读取" : "已选随附，送达待核实"}</small>
                  : check ? <small>未单独读取</small>
                  : <span className="commission-gap">未见成功读取回执</span>}
            </div>
            <div>
              {draft ? (
                <>
                  {item.final_indices?.length
                    ? <>末轮原文 {indices(item.final_indices)}</>
                    : "末轮未匹配完整原文"}
                  {check && (item.final_indices?.length ?? 0) > 1 && <small>同一版本只计一项，实测样本编号见上方校验记录。</small>}
                  <small>{item.cited_indices?.length
                    ? "收尾直接引用原文 " + indices(item.cited_indices)
                    : draft.stop_source_indices == null
                      ? "无收尾引用清单"
                      : "未见收尾直接引用原文"}</small>
                  {!!item.cited_output_indices?.length && <small>引用读取输出 {indices(item.cited_output_indices)}</small>}
                </>
              ) : interrupted && item.interrupted_request
                ? <>第 {item.interrupted_request} 次调用输入含完整原文</>
                : "暂无收尾记录"}
            </div>
            <details>
              <summary>核对摘要</summary>
              <small>{item.name} · 制品 #{item.artifact.id}</small>
              <code>SHA-256 {item.artifact.sha256}</code>
            </details>
            <MaterialPreview item={item} />
          </li>
        ))}
      </ul>
      <small>工具回执只说明读取操作成功。送达不证明模型已理解材料，引用不证明结论正确。工具输出和观察的引用在来源清单中单独列出。</small>
    </section>
  );
}
