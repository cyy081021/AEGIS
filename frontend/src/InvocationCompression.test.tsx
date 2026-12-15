import {renderToStaticMarkup} from "react-dom/server";
import {describe, expect, it} from "vitest";
import {ApiClient} from "./api";
import {LifecycleView, type CompressionMeter, type LifecycleDetail} from "./InvocationLifecycle";
import {WorkbenchContext, type State} from "./shared";

const workbench:State = {
  api:new ApiClient(), actor:"1", project:"1", role:"owner", page:"", params:new URLSearchParams(),
  epoch:0, privateReadEpoch:0, refresh:()=>{}, navigate:()=>{}
};
const history:NonNullable<LifecycleDetail["history_compression"]> = {
  summary_version:2, through_seq:5, summary_sha256:"stored-summary-sha", exact_repetitions:1, omission_reason:"",
  before:{bytes:4100, status:"counted", native:{count_mode:"exact", input_tokens:900}},
  after:{bytes:3400, status:"counted", native:{count_mode:"exact", input_tokens:720}}
};

function render(record:LifecycleDetail, compression?:CompressionMeter) {
  return renderToStaticMarkup(<WorkbenchContext.Provider value={workbench}>
    <LifecycleView record={record} compression={compression}/>
  </WorkbenchContext.Provider>);
}

describe("调用历史压缩",()=>{
  it.each([
    {saved_tokens:30, label:"节省 30 tokens"},
    {saved_tokens:-30, label:"增加 30 tokens"},
    {saved_tokens:0, label:"不变"}
  ])("显示后端报告的 Token 变化 $saved_tokens", ({saved_tokens, label})=>{
    const html = render({}, {before_tokens:250, after_tokens:250-saved_tokens, saved_tokens, comparable:true});
    expect(html).toContain("原始输入</dt><dd>250 tokens");
    expect(html).toContain(`压缩后输入</dt><dd>${250-saved_tokens} tokens`);
    expect(html).toContain(`Token 变化</dt><dd>${label}`);
    expect(html).not.toMatch(/传输字节诊断|使用的摘要|父消息与固定出处/);
  });

  it("不展示与两侧计数相矛盾的节省值",()=>{
    const html=render({}, {before_tokens:250,after_tokens:230,saved_tokens:30,comparable:true});
    expect(html).toContain("Token 变化</dt><dd>未知");
  });

  it("显示各侧的精确计数，即使两侧不可比较",()=>{
    const html = render({history_compression:history}, {
      before_tokens:250, after_tokens:230, saved_tokens:20, comparable:false
    });
    expect(html).toContain("原始输入</dt><dd>250 tokens");
    expect(html).toContain("压缩后输入</dt><dd>230 tokens");
    expect(html).toContain("Token 变化</dt><dd>未知");
  });

  it("用未知显示缺失的数值并保留零计数",()=>{
    const html = render({history_compression:history}, {after_tokens:0, saved_tokens:20, comparable:true});
    expect(html).toContain("原始输入</dt><dd>未知");
    expect(html).toContain("压缩后输入</dt><dd>0 tokens");
    expect(html).toContain("Token 变化</dt><dd>未知");
  });

  it("保留旧记录的精确计数、折叠字节和证据引用",()=>{
    const html = render({history_compression:history, input_evidence:"response_recorded"});
    expect(html).toContain("原始输入</dt><dd>900 tokens");
    expect(html).toContain("压缩后输入</dt><dd>720 tokens");
    expect(html).toContain("Token 变化</dt><dd>未知");
    expect(html).toContain("<details><summary>传输字节诊断</summary>");
    expect(html).toContain("4100 字节");
    expect(html).toContain("3400 字节");
    expect(html).toContain("已记录响应");
    expect(html).toContain("stored-summary-sha");
    expect(html).toContain("父消息与固定出处");
  });

  it("忽略旧记录里缺失或未精确计量的 native 字段",()=>{
    const html = render({history_compression:{...history,
      before:{bytes:4100, status:"counter_unavailable"},
      after:{bytes:3400, status:"counted", native:{count_mode:"estimate", input_tokens:720}}
    }});
    expect(html).toContain("原始输入</dt><dd>未知");
    expect(html).toContain("压缩后输入</dt><dd>未知");
    expect(html).toContain("Token 变化</dt><dd>未知");
    expect(html).not.toMatch(/720 tokens|3400 tokens|4100 tokens/);
    expect(render({})).not.toContain("历史压缩");
  });
});
