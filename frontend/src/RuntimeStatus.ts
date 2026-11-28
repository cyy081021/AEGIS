const capacityLimits = new Set(["budget_exceeded", "profile_byte_limit"]);

const invocationStates: Record<string,string> = {
  accepted:"已接收，等待派发", pending:"等待派发", running:"运行中", sending:"派发中",
  open:"会话已开启", closed:"会话已结束", completed:"已完成", succeeded:"结果已接纳",
  input_rejected:"派发前准入拒绝", provider_error:"Provider 失败", invalid_output:"结果校验失败",
  refused:"模型拒绝", timed_out:"调用超时", cancelled:"已取消", expired:"已过期", revoked:"授权已撤销",
  unknown:"结果未知", failed:"失败",
};

export function invocationStatus(state?:string, capacityStatus?:string) {
  if (!state) return "尚未开始";
  if (state === "input_rejected" && capacityLimits.has(capacityStatus ?? "")) return "输入容量或预算不足";
  return invocationStates[state] ?? state;
}

const researchStates: Record<string,string> = {
  pending_model:"等待下一次模型派发", awaiting_model:"模型运行中", pending_work:"已接纳，等待调度",
  awaiting_work:"工作单元运行中", awaiting_workflow:"等待输入工作流", awaiting_execution:"本地执行中",
  needs_evidence:"缺少证据", budget_exhausted:"研究预算不足", blocked:"运行阻塞",
  unknown:"结果未知", finished:"运行已结束，研究结论待独立复核",
  cancelling:"正在取消", cancelled:"已取消",
};

export function researchStatus(state:string, reason?:string) {
  if (state === "blocked" && reason?.startsWith("invocation_")) return invocationStatus(reason.slice("invocation_".length));
  return researchStates[state] ?? state;
}
