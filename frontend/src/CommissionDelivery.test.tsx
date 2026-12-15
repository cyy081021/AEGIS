import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { CommissionDelivery, CoverageNotice, QuoteContext, ReadOutputText } from "./CommissionDelivery";
import type { Brief } from "./ResearchReviewReads";

const { useRead } = vi.hoisted(() => ({ useRead: vi.fn() }));
vi.mock("./shared", async (importOriginal) => ({
  ...await importOriginal<typeof import("./shared")>(),
  useRead,
  useWorkbench: () => ({ project: "7" }),
}));

function sample(): Brief {
  return {
    contract_version: 1,
    run: { id: 1, contract_version: 1, state: "finished", revision: 5, goal_id: 3, goal_version: 1 },
    delivery: {
      progress: "运行已结束", answer: "未记录研究问题", next: "请核对未读材料",
      question_count: 0, bound_decisions: 0, read_count: 1,
      inputs: [
        { name: "m4_a4", label: "材料 4 的附件 4", artifact: { id: "4", version: 1, sha256: "a".repeat(64) },
          observations: [2], final_indices: [4] },
        { name: "m4_a5", label: "材料 4 的附件 5", artifact: { id: "5", version: 2, sha256: "b".repeat(64) } },
        { name: "m3_body", label: "材料 3 的正文", artifact: { id: "6", version: 1, sha256: "c".repeat(64) } },
      ],
    },
    draft: {
      result_schema_ref: { key: "research-step", version: 1, sha256: "d".repeat(64) },
      invocation_id: 2, snapshot_id: 3, model_judgment: "", hypothesis: "", model_statements: [],
      conditions: [], unresolved: [], stop_rationale: "", stop_source_indices: [1], sources: [],
    },
  };
}

describe("commission delivery", () => {
  it("distinguishes delivered measurements from separate reads and does not adopt prose markers", () => {
    const brief = sample();
    const d = brief.delivery!;
    d.local_check = { label: "核对", program_sha256: "d".repeat(64), samples: 1, without_result: [] };
    d.read_count = 0;
    d.inputs = [{ ...d.inputs[0], observations: [], final_indices: [4, 5], cited_indices: [5] }];
    d.next = "核对实测范围";
    const draft = brief.draft!;
    draft.summary = "材料见 #5，输出见 #1";
    draft.stop_source_indices = [5];
    d.unlisted_markers = ["#1"];
    const digest = "f".repeat(64);
    draft.sources = [
      { citation_index: 5, kind: "artifact", id: "4", version: 1, role: "measure_m4_a4-input",
        representation: "original_excerpt", excerpt_sha256: d.inputs[0].artifact.sha256, range: { start: 0, end: 4 } },
      { citation_index: 1, kind: "execution_output", id: "12", version: 1, role: "measure_m4_a4-stdout",
        representation: "original_excerpt", excerpt_sha256: digest, range: { start: 0, end: 19 },
        output: { execution_id: "2", role: "stdout", ordinal: 0 } },
    ];
    const m = { label: "讲义甲", input_index: 5, output_index: 1, input_referenced: true, output_referenced: false, has_closing_list: true };
    const a = { control: "measure_m4_a4", ordinal: 1, state: "observed", execution_id: "2", observation_id: "3",
      artifact_id: "12", artifact_version: 1, sha256: digest, measurement: m };
    brief.recorded_actions = [a];
    const render = () => renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    const original = render();
    expect(original).toContain("同号实测输出 #1 来自讲义甲");
    expect(original).toContain("答复引用 · #5</h4>");
    expect(original).not.toContain("未见成功读取回执");
    expect(original).toContain("同一版本只计一项");
    expect(original).toContain("尚未核实样本和输出是否成对引用");
    expect(original).not.toContain("其中 0 项同时引用");
    a.execution_id = "3";
    expect(render()).not.toContain("同号实测输出");
    a.execution_id = "2";
    d.unlisted_markers = [];
    d.local_check.paired_samples = 0;
    const unpaired = render();
    expect(unpaired).toContain("部分实测依据未成对引用");
    expect(unpaired).toContain('class="commission-notice" data-limited="true"');
    draft.stop_source_indices = [5, 1];
    m.output_referenced = true;
    d.local_check.paired_samples = 1;
    expect(render()).toContain("其中 1 项同时引用了样本和对应输出");
    expect(render()).not.toContain("部分实测依据未成对引用");
    expect(render()).toContain("讲义甲 · 实测输出（样本 #5）");
    expect(render()).toContain('class="commission-notice" data-limited="false"');
    d.local_check.without_result = ["另一个样本"];
    expect(render()).toContain('class="commission-notice" data-limited="true"');
  });
  it("shows literal checks only next to the matching direct citation and waits to fetch its context", () => {
    const brief = sample();
    const draft = brief.draft!;
    draft.summary = "请核对 #4「归档📚<原件>」和原始记录。";
    draft.stop_source_indices = [4];
    const [item, other] = brief.delivery!.inputs;
    item.cited_indices = other.cited_indices = [4];
    const source = { citation_index: 4, kind: "artifact", id: "4", version: 1,
      role: "manual", representation: "original", excerpt_sha256: item.artifact.sha256 };
    draft.sources = [source];
    item.quote_checks = [
      { citation_index: 4, text: "归档📚<原件>", match: "unique", range: { start: 5, end: 23 } },
      { citation_index: 4, text: "表中没有这句话", match: "absent" },
      { citation_index: 4, text: "重复标题", match: "multiple" },
      { citation_index: 4, text: "原件不可用", match: "unavailable" },
      { citation_index: 5, text: "同一原文但未引用的编号", match: "absent" },
    ];
    other.quote_checks = [{ citation_index: 4, text: "同号的另一份材料", match: "absent" }];
    useRead.mockClear();
    const render = () => renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    const html = render();
    expect(html).toContain('<p dir="auto">请核对 #4「归档📚&lt;原件&gt;」和原始记录。</p>');
    expect(html).toContain("答复引用 · #4</h4>");
    expect(html).toContain("4 处引句中有 3 处无法直接定位");
    expect(html.split("模型答复（待核实）")[0]).toContain("仅比对连续文字");
    expect(html).toContain('class="commission-notice" data-limited="true"');
    expect(html).toContain("#4 · 材料 4 的附件 4 · v1");
    expect(html).toContain("原文有一处完全相同的文字");
    expect(html).toContain("原文中未找到连续相同的文字");
    expect(html).toContain("原文有多处相同文字，无法唯一定位");
    expect(html).toContain("未能核对该版本的原文");
    expect(html).toContain("<bdi>「归档📚&lt;原件&gt;」</bdi>");
    expect(html.match(/查看引句上下文/g)).toHaveLength(1);
    expect(html).not.toContain("同一原文但未引用的编号");
    expect(html).not.toContain("同号的另一份材料");
    expect(html).not.toContain("<mark>");
    expect(useRead).not.toHaveBeenCalled();

    for (const change of [{ kind: "execution_output" }, { kind: "observation" }, { id: "8" },
      { version: 2 }, { excerpt_sha256: "f".repeat(64) }]) {
      draft.sources = [{ ...source, ...change }];
      expect(render()).not.toContain('aria-label="引句核对"');
      expect(render()).not.toContain("仅比对连续文字");
    }
    draft.sources = [source];
    brief.delivery!.missing_citations = [4];
    expect(render()).not.toContain('aria-label="引句核对"');
    brief.delivery!.missing_citations = [];
    item.quote_checks = item.quote_checks.slice(0, 1);
    expect(render()).toContain("1 处引句可定位到原文");
    draft.stop_source_indices = [];
    expect(render()).not.toContain('aria-label="引句核对"');
  });

  it("keeps the fixed original available when quote bounds are invalid or too long for a fragment", () => {
    const brief = sample();
    const draft = brief.draft!;
    draft.summary = "核对移交清单。";
    draft.stop_source_indices = [4];
    const item = brief.delivery!.inputs[0];
    item.cited_indices = [4];
    draft.sources = [{ citation_index: 4, kind: "artifact", id: "4", version: 1,
      role: "manual", representation: "original", excerpt_sha256: item.artifact.sha256 }];
    for (const { text, range } of [
      { text: "归档", range: { start: 0, end: 2 } },
      { text: "归档", range: { start: -1, end: 5 } },
      { text: "档".repeat(6000), range: { start: 0, end: 18000 } },
    ]) {
      item.quote_checks = [{ citation_index: 4, match: "unique", text, range }];
      const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
      expect(html).toContain("#4 · 材料 4 的附件 4 · v1");
      expect(html).toContain("无法在片段中定位，请展开该引用查看固定原文");
      expect(html).not.toContain("查看引句上下文");
    }
  });

  it("counts the actual UTF-8 excerpt even when the tool did not truncate its input", () => {
    const sha256 = "e".repeat(64);
    const record = { sha256, excerpt: "汉📚<b>", truncated: false, bytes: 83 };
    const show = (text: string) => renderToStaticMarkup(<ReadOutputText text={text} inputDigest={sha256} />);
    const result = show(JSON.stringify(record));
    expect(result).toContain("摘录 10 / 83 字节");
    expect(result).toContain("这份引用未包含完整原文");
    expect(result).toContain("汉📚&lt;b&gt;");
    expect(result).not.toContain("<b>");
    expect(result).toContain("查看工具输出原文");
    expect(show(JSON.stringify({ ...record, bytes: 10 }))).toContain("字节数与输入相同");
    for (const extra of [{ bytes: 9 }, { bytes: "83" }, { binary: true }, { truncated: true },
      { sha256: "8".repeat(64) }, { excerpt: null }]) {
      const other = show(JSON.stringify({ ...record, ...extra }));
      expect(other).toContain("<pre");
      expect(other).not.toContain("摘录");
    }
    expect(show("unrecognised")).toContain("unrecognised");
  });

  it("links cited reader output separately from its input without guessing from roles", () => {
    const brief = sample();
    const draft = brief.draft!;
    draft.summary = "请核对回执。";
    const item = brief.delivery!.inputs[0];
    draft.sources = [{ citation_index: 1, kind: "execution_output", id: "12", version: 1,
      representation: "original_excerpt", range: { start: 0, end: 128 }, role: "read_m4_a4-stdout",
      output: { execution_id: "3", role: "stdout", ordinal: 0 }, excerpt_sha256: "c".repeat(64) }];
    const render = () => renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    const title = "#1 · 材料 4 的附件 4 · 工具输出";
    expect(render()).not.toContain(title);
    item.cited_output_indices = [1];
    expect(render()).toContain(title);
    expect(render()).toContain("答复直接引用 0 / 3");
    expect(render()).toContain("1 项材料的读取输出");
    expect(render()).toContain("引用读取输出 #1");
    const output = draft.sources[0];
    for (const diff of [
      { kind: "observation" }, { role: "read_m4_a5-stdout" }, { representation: "converted" },
      { range: { start: 1, end: 128 } }, { excerpt_sha256: "" }, { output: undefined },
      { output: { execution_id: "3", role: "stderr", ordinal: 0 } },
    ]) {
      draft.sources[0] = { ...output, ...diff };
      expect(render()).not.toContain(title);
    }
    draft.sources[0] = output;
    brief.delivery!.missing_citations = [1];
    expect(render()).not.toContain(title);
    expect(render()).toContain("来源未匹配");
  });

  it("keeps a number in the text separate from the registered list even when a delivered original matches", () => {
    const brief = sample();
    const draft = brief.draft!;
    draft.summary = "订单 #04 的回执不在移交清单（#4，另见 #8）。";
    draft.stop_source_indices = [8];
    const input = brief.delivery!.inputs[0];
    brief.delivery!.unlisted_markers = ["#04", "#4"];
    draft.sources = [
      { citation_index: 4, kind: "artifact", role: "read-input", id: "4", version: 1,
        representation: "original_excerpt", range: { start: 0, end: 12 }, excerpt_sha256: input.artifact.sha256 },
      { citation_index: 8, kind: "material", role: "brief", id: "4", version: 1, representation: "original_excerpt" },
    ];
    const render = () => renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    const html = render();
    expect(html).toContain("#04、#4 出现在答复文字中");
    expect(html).toContain("末轮送达的同号原文，仅供对照");
    expect(html).toContain("答复引用 · #8</h4>");
    expect(html).not.toContain("收尾直接引用原文 #4");
    const source = draft.sources[0];
    for (const diff of [
      { id: "5" }, { version: 2 }, { kind: "observation" }, { representation: "converted" },
      { range: { start: 1, end: 12 } }, { excerpt_sha256: "e".repeat(64) },
    ]) {
      draft.sources[0] = { ...source, ...diff };
      expect(render()).not.toContain("末轮送达的同号原文");
    }
    draft.sources[0] = source;
    input.final_indices = [];
    expect(render()).not.toContain("末轮送达的同号原文");
  });

  it("shows the original scope as plain text without treating the summary as a grant", () => {
    const brief = sample();
    brief.draft!.summary = "模型建议扩大范围";
    const old = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(old).toContain("未能从原始委托核实授权范围");
    expect(old).not.toContain("核对委托人填写的授权范围");
    brief.delivery!.authorization_scope = "只读资料\n<em>不外发</em>";
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(html).toContain("核对委托人填写的授权范围");
    expect(html).toContain("只读资料\n&lt;em&gt;不外发&lt;/em&gt;");
    expect(html).toContain("系统未逐条强制执行");
    expect(html).not.toContain("未能从原始委托核实授权范围");
  });

  it("shows the actual answer as unverified text with its own closing references", () => {
    const brief = sample();
    brief.draft!.summary = "  The two versions disagree.\n<b>untrusted</b>  ";
    brief.draft!.stop_source_indices = [4, 7];
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(html).toContain("模型答复（待核实）");
    expect(html).toContain('<p dir="auto">  The two versions disagree.\n&lt;b&gt;untrusted&lt;/b&gt;  </p>');
    expect(html).toContain("答复引用 · #4、#7");
    expect(html).toContain("#4 · 来源未匹配");
    expect(html).toContain("#7 · 来源未匹配");
    expect(html).not.toContain("<b>untrusted</b>");
    brief.draft!.stop_source_indices = [];
    expect(renderToStaticMarkup(<CommissionDelivery brief={brief} />)).toContain("没有可核对的收尾引用编号");
  });
  it("offers fixed originals for direct citations and preserves distinct source kinds", () => {
    const brief = sample();
    const draft = brief.draft!;
    draft.summary = "Evidence cited.";
    draft.stop_source_indices = [4, 5, 7, 9, 11, 12, 13];
    const input = brief.delivery!.inputs[0];
    input.cited_indices = [4, 5, 7, 11, 12, 13];
    brief.delivery!.missing_citations = [9];
    draft.sources = [
      { citation_index: 4, kind: "artifact", role: "manual", id: "4", version: 1, representation: "original",
        excerpt_sha256: input.artifact.sha256 },
      { citation_index: 5, kind: "observation", role: "read", id: "4", version: 1, representation: "original" },
      { citation_index: 7, kind: "execution_output", role: "stdout", id: "4", version: 1, representation: "original" },
      { citation_index: 11, kind: "artifact", role: "manual", id: "4", version: 1, representation: "original",
        excerpt_sha256: "f".repeat(64) },
      { citation_index: 12, kind: "artifact", role: "manual", id: "4", version: 2, representation: "original",
        excerpt_sha256: input.artifact.sha256 },
    ];
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    const citations = html.match(/<ul class="commission-citations">[\s\S]*?<\/ul>/)?.[0];
    expect(citations).toContain("#4 · 材料 4 的附件 4 · v1");
    expect(citations).toContain("#5 · 观察 #4 v1");
    expect(citations).toContain("#7 · 工具输出 #4 v1");
    expect(citations).toContain("#9 · 来源未匹配");
    expect(citations).toContain("#11 · 原文未匹配 · 制品 #4 v1");
    expect(citations).toContain("#12 · 原文未匹配 · 制品 #4 v2");
    expect(citations).toContain("#13 · 来源未匹配");
    expect(citations?.match(/<details/g)).toHaveLength(1);
    expect(html).not.toContain("正在核验并读取固定版本");
    expect(html).not.toContain("下载固定原件");
  });
  it("shows the backend failure guidance without a stale answer or final sources", () => {
    const brief = sample();
    brief.run.state = "blocked";
    brief.delivery!.answer = "本轮清单有 5 个来源，模型收尾时引用了范围外的 #7。";
    brief.delivery!.next = "未接纳该答复。来源可能包括委托说明或操作记录，不能按文件顺序替换编号。";
    brief.draft!.summary = "Stale result";
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(html).toContain(brief.delivery!.answer);
    expect(html).toContain(brief.delivery!.next);
    expect(html).not.toContain("Stale result");
    expect(html).not.toContain("末轮原文 #4");
  });
  it("separates interrupted request inputs from reads and citations", () => {
    const brief = sample();
    brief.run.state = "blocked";
    brief.draft = null;
    const delivery = brief.delivery!;
    delivery.include_originals = true;
    delivery.inputs[1].interrupted_request = 3;
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(html.match(/第 3 次调用输入含完整原文/g)).toHaveLength(1);
    expect(html).toContain("已选随附，未另行读取");
    expect(html).toContain("没有可核对的答复引用");
    expect(html).not.toContain("收尾直接引用原文");
    const rows = html.split("</li>");
    const verified = rows.find((row) => row.includes("材料 4 的附件 5"));
    const unverified = rows.find((row) => row.includes("材料 3 的正文"));
    expect(verified).toContain("第 3 次调用输入含完整原文");
    expect(verified).not.toContain("已选随附，送达待核实");
    expect(unverified).toContain("已选随附，送达待核实");
    expect(unverified).not.toContain("输入含完整原文");
    brief.run.state = "pending_model";
    const live = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(live).not.toContain("第 3 次调用输入含完整原文");
    expect(live).toContain("已选随附，送达待核实");
  });
  it("counts read receipts separately from original text cited at finish", () => {
    const brief = sample();
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    for (const text of ["未记录研究问题", "1 / 3", "2 项缺少成功回执", "末轮原文 #4", "未见收尾直接引用原文", "v2"])
      expect(html).toContain(text);
    expect(html).not.toContain("收尾直接引用原文 #4");
    expect(html).not.toContain("模型判断");
    brief.delivery!.inputs[0].cited_indices = [4];
    brief.draft!.stop_source_indices = [4];
    expect(renderToStaticMarkup(<CommissionDelivery brief={brief} />)).toContain("收尾直接引用原文 #4");
  });
  it("shows original delivery gaps ahead of the reply even with on-demand reads", () => {
    const brief = sample();
    const draft = brief.draft!;
    draft.summary = "根据交接单判断。";
    brief.delivery!.inputs[0].final_indices = [4, 6];
    const render = () => renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    draft.stop_source_indices = [];
    const html = render();
    const before = html.split("模型答复（待核实）")[0];
    expect(html).toContain(draft.summary);
    expect(before).toContain("末轮原文送达 1 / 3");
    expect(before).toContain("答复直接引用 0 / 3");
    expect(before).toContain("核对末轮缺少的 2 项原文");
    expect(before).toContain("材料 4 的附件 5、材料 3 的正文");
    expect(before).toMatch(/<summary>[^<]*核对末轮缺少的 2 项原文[^<]*<span[^>]*>材料 4 的附件 5、材料 3 的正文<\/span><\/summary>/);
    expect(before).not.toContain("材料 4 的附件 4");
    expect(before).not.toContain("核验后的制品字节");
    draft.stop_source_indices = null;
    expect(render()).toContain("无收尾引用清单");
    expect(render()).not.toContain("答复直接引用 0 / 3");
  });

  it("keeps long lists out of the opening line without losing the complete input list", () => {
    const brief = sample();
    brief.draft!.summary = "在收到的资料内判断。";
    const inputs = brief.delivery!.inputs;
    inputs[0].final_indices = [];
    inputs.push({ ...inputs[0], name: "fourth", label: "<旧>第四份" });
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    const [basis, rest] = html.split("模型答复（待核实）");
    expect(basis).toContain("核对末轮缺少的 4 项原文");
    expect(basis).toContain("另有 1 项");
    expect(basis).not.toContain("第四份");
    expect(rest).toContain("&lt;旧&gt;第四份");
  });

  it("keeps partial observations on a stopped run without assuming closing citations", () => {
    const brief = sample();
    brief.run.state = "cancelled";
    brief.draft = null;
    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(html).toContain("观察 #2");
    expect(html).toContain("缺少成功读取回执：材料 4 的附件 5、材料 3 的正文");
    expect(html).toContain('aria-label="查看固定原文 材料 4 的附件 5"');
    expect(html).toContain("暂无收尾记录");
    expect(html).not.toContain("运行尚未结束");
  });
  it("reports delivered originals independently of zero tool receipts", () => {
    const brief = sample();
    const delivery = brief.delivery!;
    delivery.include_originals = true;
    delivery.read_count = 0;
    delivery.next = "可按固定版本核对答复";
    delivery.inputs.forEach((item, index) => {
      item.final_indices = [index + 4];
      delete item.observations;
    });
    delivery.inputs[0].cited_indices = [4];
    brief.draft!.summary = "模型答复";
    brief.draft!.stop_source_indices = [4];
    brief.draft!.sources = [{
      citation_index: 4, kind: "artifact", role: "manual", id: "4", version: 1, representation: "original",
      excerpt_sha256: delivery.inputs[0].artifact.sha256,
    }];

    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(html).toContain("已请求随首轮附上固定原文");
    expect(html).toContain("末轮原文送达 3 / 3");
    expect(html).toContain("答复直接引用 1 / 3");
    expect(html).toContain("工具读取回执 0 / 3");
    expect(html).toContain("随附原文，无需另行读取");
    expect(html).not.toContain("无成功工具读取回执");
    expect(html).toContain('data-limited="false"');
    expect(html).toContain("#4 · 材料 4 的附件 4 · v1");
    expect(html).toContain("引用不证明结论正确");
    expect(html).not.toContain("未读");
    expect(html).not.toContain("缺少成功回执");
    expect(html).not.toContain("末轮未匹配完整原文");
  });

  it("counts materials once and names gaps in a partially delivered original selection", () => {
    const brief = sample();
    const delivery = brief.delivery!;
    delivery.include_originals = true;
    delivery.inputs[0].final_indices = [4, 5];
    delivery.inputs[0].cited_indices = [4, 5];
    delivery.inputs[1].final_indices = [];
    delivery.inputs[1].cited_indices = [];

    const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
    expect(html).toContain("末轮原文送达 1 / 3");
    expect(html).toContain("已选随附，送达待核实");
    expect(html).toContain("答复直接引用 1 / 3");
    expect(html).toContain("工具读取回执 1 / 3");
    expect(html).toContain('核对末轮缺少的 2 项原文<span dir="auto">材料 4 的附件 5、材料 3 的正文</span></summary>');
    expect(html.match(/末轮未匹配完整原文/g)).toHaveLength(2);
    expect(html).toContain("工具读取成功");
    expect(html).toContain("观察 #2");
    expect(html).not.toContain("缺少成功读取回执");
  });

  it.each(["running", "finished"])(
    "shows the originals request and tool receipts without claiming delivery for %s without a final draft",
    (state) => {
      const brief = sample();
      brief.run.state = state;
      if (state === "finished") brief.draft = null;
      brief.delivery!.include_originals = true;
      brief.delivery!.inputs[0].cited_indices = [4];
      brief.delivery!.missing_citations = [9];

      const html = renderToStaticMarkup(<CommissionDelivery brief={brief} />);
      expect(html).toContain("已请求随首轮附上固定原文");
      expect(html).toContain("暂无收尾记录，末轮送达与引用尚待核对");
      expect(html).toContain("工具读取回执 1 / 3");
      expect(html).toContain("观察 #2");
      expect(html).not.toContain("末轮原文送达 ");
      expect(html).not.toContain("答复直接引用 ");
      expect(html).not.toContain("收尾中未匹配送达清单的编号");
    },
  );
  it("discloses coverage limits without changing execution or model budgets", () => {
    const view = (calls: string, executions: string) =>
      renderToStaticMarkup(<CoverageNotice inputs={3} calls={calls} executions={executions} />);
    expect(view("4", "2")).toContain("最多允许读取 2 项");
    expect(view("1", "2")).toContain("最多允许读取 0 项");
    expect(view("2", "3")).toContain("最多允许读取 1 项");
    expect(view("4", "3")).toContain("次数上限允许逐项读取");
    expect(view("", "2")).toBe("");
  });
});

describe("quote context from a fixed byte range", () => {
  const artifact = { id: "9007199254740993", version: 2, sha256: "a".repeat(64) };
  const encoder = new TextEncoder();
  const text = "归档📚<原件>";
  const prefix = "前".repeat(70) + "。a";
  const suffix = "b" + "后".repeat(70);
  const start = encoder.encode(prefix).length;
  const end = start + encoder.encode(text).length;
  const bounds = { start, end, offset: start - 192, limit: end - start + 384 };
  const bytes = encoder.encode(prefix + text + suffix);
  const base64 = (values: Uint8Array) => btoa(String.fromCharCode(...values));
  const response = (value = bytes) => {
    const stop = Math.min(value.length, bounds.offset + bounds.limit);
    return {
      project_id: 7, artifact_id: artifact.id, version: artifact.version, offset: bounds.offset, end: stop,
      byte_length: value.length, representation: "excerpt", source_kind: "artifact",
      source_representation: "original_bytes", integrity_basis: "registered_sha256", sha256: artifact.sha256,
      excerpt_sha256: "b".repeat(64), content_base64: base64(value.subarray(bounds.offset, stop)),
    };
  };
  const render = (data: ReturnType<typeof response>) => {
    useRead.mockReset().mockReturnValue({ data, loading: false, error: "" });
    return renderToStaticMarkup(<QuoteContext artifact={artifact} text={text} bounds={bounds} />);
  };

  it("cleans up partial edge characters around an exact Chinese quote with emoji and escapes markup", () => {
    const html = render(response());
    expect(useRead).toHaveBeenCalledWith(
      `/projects/7/artifacts/${artifact.id}/versions/2/range?offset=${bounds.offset}&limit=${bounds.limit}`, "private",
    );
    const expected = `…${"前".repeat(46)}。a<mark>归档📚&lt;原件&gt;</mark>b${"后".repeat(47)}…`;
    expect(html).toContain(expected);
    expect(html).toContain("本机无法复算片段摘要");
    expect(html).not.toContain("�");
    expect(html).not.toContain("<原件>");
  });

  it("suppresses a highlight when verification, representation, byte offsets or text disagree", () => {
    const data = response();
    const control = bytes.slice();
    control[start - 1] = 0;
    const malformed = bytes.slice();
    malformed[start] = 0x80;
    for (const result of [
      { ...data, sha256: "c".repeat(64) },
      { ...data, excerpt_sha256: "错误摘要" },
      { ...data, artifact_id: "5" },
      { ...data, version: 3 },
      { ...data, source_kind: "execution_output" },
      { ...data, source_representation: "converted_text" },
      response(encoder.encode(prefix + text.replace("归", "卷") + suffix)),
      response(bytes.subarray(0, end - 1)),
      response(control),
      response(malformed),
    ]) {
      const html = render(result);
      expect(html).not.toContain("<mark>");
      expect(html).toContain("查看");
    }
  });
});
