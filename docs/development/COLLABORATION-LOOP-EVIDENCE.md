# 专业 Worker 协作回路：可用、可行、但基本没被用起来

2026-12-04。问题：AEGIS 真的会用“主 Agent 组织专业 Worker”这条回路吗？
数据来自 `work/*/run.json` 全量与各次 `service.log`。

## 1. 普查

```
有记录状态的运行 53 次
其中发生过委派 4 次：
  shared-reports-narrow-008  api_identity active    → blocked（specialist_admission: delegation_not_available）
  shared-reports-narrow-014  api_identity active    → blocked（同上）
  shared-reports-narrow-024  api_identity returned  → blocked（invocation_input_rejected，与委派无关）
  shared-reports-narrow-025  api_identity returned  → finished
```

也就是：**尝试率 4/53，完成率 1/53**。唯一完整跑通的是 `narrow-025`，
而那一轮的使命是被专门写成“要求一次委派检查”的（提交 `868e4b7`：
*Ask for one delegated check so the handover can be observed*）。

## 2. 新对象上：一次都没有

`docs` 系列 8 次运行，专业候选 `api_identity` 在**每一轮的报文里都可见**：

```
docs-live-001  8 轮，delegate 控制可见 8 轮，委派 0
docs-live-002  6 轮，可见 6 轮，委派 0
docs-live-003  8 轮，可见 8 轮，委派 0
docs-live-004  7 轮，可见 7 轮，委派 0
docs-live-005  9 轮，可见 9 轮，委派 0
docs-live-006 10 轮，可见 10 轮，委派 0
docs-live-007  7 轮，可见 7 轮，委派 0
docs-clean-001 10 轮，可见 10 轮，委派 0
```

所以不是“看不见才没用”，是看见了也不用。

## 3. 为什么不用：委派不增加能力，只增加开销

`internal/exportcheck/delegation.go:232-243` 的 `remainingRoundBudget()`：

```go
executions = r.plan.MaxExecutions - len(r.Actions)
if assignment := r.activeDelegation(); assignment != nil {
    executions = min(executions, sp.MaxExecutions - r.assignedExecutions(...))
}
```

执行预算是**一个共享池**，Worker 不额外获得执行额度；而委派本身要占一轮
（分配消息、Worker 的轮次都要算模型调用）。在这些对象上，
主 Agent 自己就能把三次检查做完，委派等于用更多调用换同样的覆盖——
一个会算预算的协调者没有理由这么做。

## 4. 拒绝路径是致命的

`narrow-008`/`narrow-014` 两次都是“控制当时不可用却去请求”，
返回 `delegation_not_available`，然后整次 Run 置 `blocked`。
`narrow-025` 里这个控制在 9 轮中只可见 4 轮，说明它的可用性本身是波动的；
在隐藏的那几轮请求就等于自毁。

## 5. 验收上怎么算

- **可以算“演示过”**：`narrow-025` 里 Worker 返回摘要，主 Agent 核对了底层 stdout（obs:3、obs:4）
  与 catalog（obs:2），并据此把判断从“租户隔离”改成“对象隔离”——回路是真的走通的。
- **不能算“自发”**：那一次是使命措辞要求的；在新对象上 8 次运行、控制全程可见、
  共 73 轮报文，自发委派 0 次。按 `ACCEPTANCE-RESEARCH-2026-12-02.md` 的说法，
  未发生委派的运行不能记作“专业委派通过”。
- **拒绝会败掉整批**：4 次尝试里 2 次死在这条路上。

## 6. 可选的改法（本轮只记，不改）

1. 给 Worker 独立的执行额度（而不是共享池），让委派真正增加能力；
2. 让控制可见性在单次运行内稳定，或把 `delegation_not_available` 变成可重试的拒绝
   而不是终止（与 `RUN-OUTCOME-TALLY-2026-12-04.md` 里第 2 条候选改法同源）；
3. 保持现状，并在验收里写明“协作回路演示过一次、未自发复现”。

我倾向第 2 条先做，因为它同时能救回 `finding_admission` / `question_step_rejected`
那几类损失；第 1 条改变预算语义，属于产品决定。

## 7. 局限

- 只统计了留有 `run.json` 的运行；更早的尝试没有证据。
- `narrow-008/014` 的 `delegation_not_available` 具体触发条件没有继续追到代码级，
  只能确认它是“当时不可用”，而不是配置缺失。
- 4 次尝试的样本量很小，不能给“协作使用率”定一个稳定数值。
