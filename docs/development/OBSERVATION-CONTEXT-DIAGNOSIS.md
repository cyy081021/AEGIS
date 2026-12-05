# `observation_context_rejected` 根因：pin 上限 16，四个观测点全部吻合

2026-12-06。**外部模型调用 0**。
本文件**取代**上一版（该版撤回了算术，理由是把研究视图的源列表误当成 pin 集合）。

## 1. 关键区分：研究视图的源列表 ≠ pin 集合

上一版我数出状态里有 15 个源，据此撤回了"17 > 16"。
**那是错的**：状态里的 `observations` 数组是**研究视图**的引用列表，
而 `observe()` 构建的是**另一组东西**：

```go
// advance.go:880-911
for i := len(r.Actions) - 1; i >= 0; i-- {              // 每个有观察的 action：
	pins = append(pins,
		sourcePin("execution_output", ...),               //   1
		sourcePin("observation", ...))                    //   1
}
for _, record := range seed.TypedSources {               // 初始快照的类型化源
	pins = append(pins, record.FixedSourceV2)
}
for _, action := range r.Actions {                       // 每个有观察的 action：
	if input, err := observedInputPin(...); input != nil {
		pins = append(pins, *input)                       //   派生输入 1
	}
}
```

## 2. 种子源数量：实测为 1

`docs-cover-v5-001` round-10 的状态（msg 19，16095 字符，构建于 5 次执行之后）：

```
all kind values: {'export_check_run': 5, 'goal': 1, 'artifact': 6,
                  'execution_environment': 5, 'execution': 10,
                  'fixed_capability': 3, 'accepted_action': 5,
                  'invocation': 5, 'observation': 10, 'material': 1}
```

**`material: 1`** —— 种子类型化源是 1 个材料（服务手册）。
`accepted_action: 5` 确认这是 5 次执行后的状态。

## 3. 算术与四个观测点

上限在 `fixed_v2.go:158`：`len(q.Sources) > 16` → 裸 `ErrInvalid`。

| 运行 | 完成 action | 观察 pin (×2) | 派生 pin | 种子 | **合计** | 实际结果 |
|---|---|---|---|---|---|---|
| `docs-cover-v4-001` | 4 | 8 | 2 | 1 | **11** | 通过（budget_exhausted）✓ |
| `docs-cover-v5-002` | 5 | 10 | 4 | 1 | **15** | 通过（finished）✓ |
| **`docs-cover-v3-002`** | **6** | **12** | **4** | **1** | **17** | **拒绝** ✓ |
| **`docs-cover-v5-001`** | **6** | **12** | **4** | **1** | **17** | **拒绝** ✓ |

**假设与全部四个观测一致**，包括两个通过与两个拒绝。

## 4. 时序

```
round 8  第 5 次执行完成 → observe() 构建 round-10 的状态（5 action → 15 pin，通过）
round 10 模型 act inspect_item → 第 6 次执行被准入并执行
         → observe() 为下一轮构建 pins（6 action → 12 + 4 + 1 = 17 > 16）
         → FreezeV2 返回裸 ErrInvalid
         → observation_context_rejected（不在 retryableRefusal，无修正回合）
         → blocked，没有收尾总结
```

## 5. 为什么这是缺陷

1. **声明的额度不可达**。`max_executions = 6` 写在 plan 里，
   但第 6 次执行完成后运行**无法再产生任何模型轮**——包括 `finish`。
   实际有效上限是 **5 次执行**（当有 4 个派生输入时）。
2. **失败分类误导**。报的是"上下文被拒"，真实原因是"用满声明额度后无法构建快照"。
3. **摧毁最好的运行**。两次都发生在 **4/4 覆盖**之后——模型查完所有对象，
   却拿不到收尾机会，**整份报告丢失**。
4. **模型无从得知**。状态里 `executions_remaining` 按声明值算，
   v5-001 的 thought 写「剩余 1 次执行用于覆盖…」。

## 6. 与模型行为的关系

上一轮确认的"模型记错自己的覆盖"是**触发时机**（它选择在此时再查一次）。
但**根因是平台**：即使判断正确，只要用满 6 次执行，同样会在 `observe()` 被终止。

## 7. 建议的修复方向（未实施）

最小改动是**让第 6 次执行完成后的终止走正确边界**：在 `observe()` 之前判断
`len(r.Actions) >= r.plan.MaxExecutions`，若已达上限则直接 `budget_exhausted`，
或允许一次仅含 `finish` 的模型轮，而不是构建快照失败后落成 `observation_context_rejected`。

这样运行能拿到收尾总结，而不是整份报告丢失。
**这属于修正一个错误的边界分类，不新增门、不扩容量、不建调度框架。**

另一方向是协调 16 与 `max_executions`（例如把 `max_executions` 降到 5），
但那会让额度声明与实际一致却减少研究次数，方向更差。

## 8. 诚实的限制

- **这是推算，不是运行时读数**。我没有直接读出失败时刻的 `len(q.Sources)`——
  `admissionError` 的 `%v` 对裸 `ErrInvalid` 只打印 `invalid input`。
  但推算与四个观测点全部一致，且 `material: 1` 是从状态里实测的。
- 种子源按 `material: 1` 计；`artifact: 6` 是否也进入 pin 集合**未确认**。
  若进入，则合计更高、结论不变；若不进入，17 仍然成立。
- 四个观测点都来自 cover 目标；**其他目标在 6 次执行后是否同样触发，未验证**。

原始材料：`work/docs-cover-v3-002/`、`docs-cover-v5-001/`、
`docs-cover-v4-001/`、`docs-cover-v5-002/`
（各 `run.json`、`frozen-plan.json`、`rounds/round-10.json` 的 `effective_messages`）、
`internal/contextmanager/fixed_v2.go:157-159`、
`internal/exportcheck/advance.go:679-686, 854-933`。
