import {createElement} from "react";
import {renderToStaticMarkup} from "react-dom/server";
import {describe, expect, it} from "vitest";
import type {InvocationDetail} from "./InvocationCapacity";
import {ProgressiveReceipts, ProgressiveCatalog, readCatalogExcerpt} from "./ProgressiveRead";

const source = {kind:"artifact", id:"9007199254740993", version:1, representation:"original_excerpt",
  original_sha256:"a".repeat(64), excerpt_sha256:"b".repeat(64), range:{start:8,end:15}};
const candidate = {handle:"h1", title:"文档", source, original_bytes:20,
  body_availability:"bounded_range" as const, delivery:"partial" as const, covered_ranges:[{start:8,end:11}]};
const candidateProjection = {
  mode:"confirmed-ranges@1", candidates:[candidate, {
    ...candidate, handle:"h2", source:{...source,version:2,range:undefined}, body_availability:"locator_only",
    delivery:"none", covered_ranges:[],
  }], available_actions:["read","finish"],
  tool_result:{confirmed_ranges:[{handle:"h1", source, content_state:"prepared",citation_index:2}]},
};

describe("confirmed range workbench", () => {
  it("previews the exact UTF-8 range from the same fixed version", () => {
    const body = {...source,content:"甲🙂"};
    expect(readCatalogExcerpt([body],candidate,{start:11,end:15})).toBe("🙂");
    expect(() => readCatalogExcerpt([body],candidate,{start:9,end:15})).toThrow("UTF-8");
    expect(() => readCatalogExcerpt([{...body,version:2}],candidate,{start:11,end:15})).toThrow("不可用");
    expect(() => readCatalogExcerpt([{...body,excerpt_sha256:"c".repeat(64)}],candidate,{start:11,end:15})).toThrow("不可用");
    expect(() => readCatalogExcerpt([body],candidate,{start:11,end:16})).toThrow("超出");
  });

  function record(input_evidence: string, key = "document-feedback"): InvocationDetail {
    return {id:12,input_evidence,input_sha256:"test",state:input_evidence==="prepared"?"input_rejected":"succeeded",
      result_schema_ref:{key,version:1},effective_messages:[{role:"user",content:JSON.stringify(candidateProjection)}]};
  }

  it("keeps an assembled range distinct from a provider response", () => {
    const html = (status: string) => renderToStaticMarkup(createElement(ProgressiveReceipts,{record:record(status)}));
    expect(html("prepared")).toContain("已装配，尚无派发证据");
    expect(html("prepared")).not.toContain("已记录接收端响应");
    expect(html("dispatch_checkpoint")).toContain("接收结果未知");
    expect(html("response_recorded")).toContain("已记录接收端响应");
    expect(html("prepared")).toContain("引用 #2");
  });

  it("renders locator and coverage independently and ignores a copied projection in a different profile", () => {
    const html = renderToStaticMarkup(createElement(ProgressiveCatalog,{record:record("prepared")}));
    expect(html).toContain("部分摘录");
    expect(html).toContain("仅目录定位");
    const ordinary = renderToStaticMarkup(createElement(ProgressiveCatalog,{record:record("prepared","document-review")}));
    expect(ordinary).toBe("");
  });
});
