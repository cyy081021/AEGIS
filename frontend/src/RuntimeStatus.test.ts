import {expect,it} from "vitest";
import {invocationStatus,researchStatus} from "./RuntimeStatus";

it("keeps capacity rejection, provider failure, invalid drafts and unknown separate",()=>{
  expect(invocationStatus()).toBe("尚未开始");
  expect(invocationStatus("running")).toBe("运行中");
  expect(invocationStatus("input_rejected","budget_exceeded")).toBe("输入容量或预算不足");
  expect(invocationStatus("input_rejected","deployment_changed")).toBe("派发前准入拒绝");
  expect(invocationStatus("provider_error")).toBe("Provider 失败");
  expect(invocationStatus("invalid_output")).toBe("结果校验失败");
  expect(invocationStatus("unknown")).toBe("结果未知");
  expect(invocationStatus("succeeded")).toBe("结果已接纳");
});

it("uses the persisted research outcome independently of invocation status",()=>{
  expect(researchStatus("needs_evidence","model_requested_evidence")).toBe("缺少证据");
  expect(researchStatus("budget_exhausted")).toBe("研究预算不足");
  expect(researchStatus("blocked","invocation_provider_error")).toBe("Provider 失败");
  expect(researchStatus("unknown")).toBe("结果未知");
  expect(researchStatus("finished")).toMatch(/研究结论待独立复核/);
});
