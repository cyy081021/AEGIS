import {renderToStaticMarkup} from "react-dom/server";
import {describe, expect, it} from "vitest";
import {InvocationTokenSummary, meteredInvocationURL, type CapacityDetail} from "./InvocationCapacity";

const render=(record:CapacityDetail)=>renderToStaticMarkup(<InvocationTokenSummary record={record}/>);
const base={version:1,default_window_tokens:131072,preflight_measurement:"exact" as const};
const measured={...base,configured_window_tokens:131072,deployment_window_tokens:180000,
  effective_window_tokens:131072,available_input_tokens:130496};

describe("per-invocation context meter",()=>{
  it("uses the recorded input allowance, keeping deployment and session separate",()=>{
    const html=render({
      capacity:{count_mode:"exact",context_window:180000,available_input_tokens:179424,remaining_tokens:161062},
      context_meter:{...measured,input_tokens:18362,reported_input_tokens:18367,remaining_input_tokens:112134}
    });
    expect(html).toContain("128K（131072 tokens）");
    expect(html).toContain("部署窗口</dt><dd>180000 tokens");
    expect(html).toContain("本次有效窗口</dt><dd>131072 tokens");
    expect(html).toContain("可用输入</dt><dd>130496 tokens");
    expect(html).toContain("余下输入空间</dt><dd>112134 tokens");
    expect(html).toContain("可用输入占用率</dt><dd>14.1%");
    expect(html).toContain("实际输入精确计数</dt><dd>18362 tokens");
    expect(html).toContain("Provider 报告输入</dt><dd>18367 tokens");
    expect(html).not.toMatch(/179424|161062/);
  });
  it("reports the overage on a rejected input",()=>{
    const html=render({context_meter:{...measured,input_tokens:153638,remaining_input_tokens:-23142}});
    expect(html).toContain("超出可用输入</dt><dd>23142 tokens");
    expect(html).not.toContain("余下输入空间");
    expect(html).toContain("Provider 报告输入</dt><dd>未报告");
  });
  it.each([0,100])("separates unknown preflight from provider usage %i",reported=>{
    const html=render({
      capacity:{count_mode:"cloud_message_bytes@1",input_bytes:9903,max_input_bytes:65536},
      context_meter:{...base,preflight_measurement:"unknown",reported_input_tokens:reported}
    });
    expect(html).toContain("本次有效窗口</dt><dd>未知");
    expect(html).toContain("发送前输入计数</dt><dd>未知");
    expect(html).toContain("Provider 报告输入</dt><dd>"+reported+" tokens");
    expect(html).toContain("9903 字节");
    expect(html).not.toMatch(/9903 tokens|占用率|本次配置窗口/);
  });
  it("does not present a configured window as enforced when preflight is unknown",()=>{
    const html=render({
      capacity:{count_mode:"cloud_message_bytes@1",input_bytes:9903,max_input_bytes:65536},
      context_meter:{...base,configured_window_tokens:131072,deployment_window_tokens:180000,
        preflight_measurement:"unknown",reported_input_tokens:100}
    });
    expect(html).toContain("本次配置窗口</dt><dd>128K（131072 tokens）");
    expect(html).toContain("本次有效窗口</dt><dd>未知");
    expect(html).toContain("本次只记录配置窗口；Token 窗口未强制执行，仍按字节上限检查");
    expect(html).toContain("Provider 报告输入</dt><dd>100 tokens");
    expect(html).not.toContain("本次有效窗口</dt><dd>131072");
  });
  it("keeps an independently recorded window and a zero count",()=>{
    const html=render({context_meter:{...base,deployment_window_tokens:8192,effective_window_tokens:8192,
      available_input_tokens:0,remaining_input_tokens:0,input_tokens:0}});
    expect(html).toContain("本次有效窗口</dt><dd>8192 tokens");
    expect(html).toContain("余下输入空间</dt><dd>0 tokens");
    expect(html).not.toMatch(/NaN|Infinity|占用率|本次配置窗口/);
  });
  it("does not use a larger deployment allowance when an older server omits the projection",()=>{
    const html=render({capacity:{count_mode:"exact",input_tokens:10,available_input_tokens:179424,
      document_context_window:{profile_byte_limit:24000,message_bytes:41000}}});
    expect(html).toContain("可用输入</dt><dd>未知");
    expect(html).not.toMatch(/179424|131072/);
    expect(html).toContain("24000 字节");
    expect(meteredInvocationURL("/projects/1/invocations/2")).toBe("/projects/1/invocations/2?context_meter=1");
  });
});
