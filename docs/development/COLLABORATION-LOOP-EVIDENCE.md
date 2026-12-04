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

## 4. 拒绝路径是致命的，而且原因很具体

`narrow-014` 的服务日志写的是：

```
delegation refused: contract="specialist-delegation@1" specialists=1 active=true
research run 1: specialist_admission rejected: invalid input: delegation_not_available
```

也就是**上一次委派还在进行中，又发了一次委派**。`delegation.go:447-450` 的
`visibleSpecialists()` 在委派进行时返回 nil（控制从状态里消失），
但控制名在首轮下发的 plan 里仍然存在——模型按首轮的记忆发起第二次请求，
被 `beginDelegation` 拒掉，整次 Run 终止。`narrow-008` 属于同一类（记录里委派状态是 `active`）。
`narrow-024` 的委派本身是成功返回的，死因是别处的 `invocation_input_rejected`。

## 5. 已修的一处：把“门关着”说出来

`7c6a011`：轮次报文新增 `delegation_state: available|active`；
处于 active 时，逐轮提醒里直接写“specialist 控制已关闭，再请求会被拒并终止运行”，
首轮长指引也加了一句。判断依据是“控制的缺席被当成了许可”，所以修的是状态可见性，
不是放宽拒绝。三个测试覆盖 available / active / 无契约时字段不出现。

## 5. 验收上怎么算

- **可以算“演示过”**：`narrow-025` 里 Worker 返回摘要，主 Agent 核对了底层 stdout（obs:3、obs:4）
  与 catalog（obs:2），并据此把判断从“租户隔离”改成“对象隔离”——回路是真的走通的。
- **不能算“自发”**：那一次是使命措辞要求的；在新对象上 8 次运行、控制全程可见、
  共 73 轮报文，自发委派 0 次。按 `ACCEPTANCE-RESEARCH-2026-12-02.md` 的说法，
  未发生委派的运行不能记作“专业委派通过”。
- **拒绝会败掉整批**：4 次尝试里 2 次死在这条路上。

## 6. 撤回上一轮那条“把拒绝改成可重试”的建议

上一轮我建议把 `platform.ErrInvalid` 类拒绝改成限次可重试。读过代码后撤回：

- `internal/exportcheck/correction.go:129` 的修正回合是**故意窄**的：
  `correctableIssue` 只放行 `enum_invalid`（限定在 `check.outcome` / `proposal.checks`）
  与 `summary_too_long`。
- `correction_test.go:82-87` 明确写了 `shape_invalid` 与
  `response_input_source_mismatch` **不可修正**，理由是“无法证明可修复性”。
  换句话说，把整类拒绝改成重试会推翻一个有注释、有测试的设计决定。

所以现在的做法统一成“**预防而不是重试**”：把模型需要知道的规则提前放进状态
（`record_finding_outcome`、`delegation_state`）。这类改动不改变判定门槛，也不放宽预算。

## 7. 仍未解的一件事

Worker 不额外获得执行额度（共享池），所以委派在“执行次数是瓶颈”的对象上仍然不划算。
这属于预算语义，是产品决定，本轮没有改。

## 8. 局限

- 只统计了留有 `run.json` 的运行；更早的尝试没有证据。
- 4 次尝试的样本量很小，不能给“协作使用率”定一个稳定数值。
- `delegation_state` 目前只有单测覆盖，还没有在真实运行里出现（`docs` 系列都没委派过）。
