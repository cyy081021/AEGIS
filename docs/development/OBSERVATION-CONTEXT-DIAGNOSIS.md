# `observation_context_rejected` 根因：pin 上限 16 在第 6 次执行后被触发，运行无法收尾

2026-12-06。**外部模型调用 0**。
上一轮我只确定了触发条件；本轮确定机制，并发现它比"一次拒绝"严重。

## 1. 机制

`internal/contextmanager/fixed_v2.go:157-159`：

```go
func (q PinRequestV2) validate() (map[string]bool, error) {
	if q.ContractVersion != 2 || len(q.Sources) > 16 || q.Search < 0 ||
		q.NoSources != (len(q.Sources) == 0) || q.Sources == nil {
		return nil, platform.ErrInvalid          // 裸 ErrInvalid，无 reason
	}
```

**pin 集合硬上限 16**，超限返回裸 `platform.ErrInvalid`。

`internal/exportcheck/advance.go:880-896` 为下一次模型轮构建 pins：

```go
for i := len(r.Actions) - 1; i >= 0; i-- {           // 每个有观察的 action：
	pins = append(pins,
		sourcePin("execution_output", ...),         //   1 个
		sourcePin("observation", ...))              //   1 个
}
for _, record := range seed.TypedSources {           // 种子源（手册材料等）
	pins = append(pins, record.FixedSourceV2)
}
for _, action := range r.Actions {                   // 每个有观察的 action：
	if input, err := observedInputPin(...); input != nil {
		pins = append(pins, *input)                 //   派生输入 1 个
	}
}
```

## 2. 算术与实测

| 运行 | 完成 action | 观察 pin | 派生输入 pin | 小计 | 结果 |
|---|---|---|---|---|---|
| `docs-cover-v4-001` | 4 | 8 | 2 | **10** | budget_exhausted（正常） |
| `docs-cover-v5-002` | 5 | 10 | 4 | **14** | finished（正常） |
| **`docs-cover-v3-002`** | **6** | **12** | **4** | **16** | **blocked** |
| **`docs-cover-v5-001`** | **6** | **12** | **4** | **16** | **blocked** |

**小计 16 + 任何 1 个种子材料源 = 17 > 16 → 拒绝。**
两个被 block 的运行小计恰好都是 16；完成的都是 10 与 14。

## 3. 为什么预算检查没有先拦住

两个运行的 plan 都是 `max_executions = 6`，且都完成了 6 次执行。
`advance.go:684` 的预算检查 `len(r.Actions) >= r.plan.MaxExecutions` 应当返回 `budget_exhausted`。

**但 `observe()`（line 854）是在一次执行完成之后、为下一轮模型构建快照时调用的**，
不是在第 7 次执行的准入路径上。所以：

```
第 6 次执行完成
  → observe() 为下一轮构建 pins
  → 12 + 4 + 种子源 > 16
  → FreezeV2 返回裸 ErrInvalid
  → admissionError 记为 observation_context_rejected（不在 retryableRefusal，无修正回合）
  → 运行 blocked，**没有收尾总结**
```

## 4. 这为什么是缺陷，而不只是"一次拒绝"

1. **声明的额度不可达**。`max_executions = 6` 写在 plan 里，但 6 次执行完成后
   运行**无法再产生任何模型轮**——包括 `finish`。实际有效上限是 5 次执行（当有 4 个派生输入时）。
2. **失败分类误导**。`observation_context_rejected` 表示"上下文被拒"，
   而真实原因是"已达执行上限后无法构建快照"。
3. **摧毁最好的运行**。两次都发生在 **4/4 覆盖**之后——模型查完了所有对象，
   却拿不到收尾机会，**整份报告丢失**。
4. **模型无从得知**。状态里 `executions_remaining` 仍显示可用（v5-001 的 thought
   写「剩余 1 次执行用于覆盖…」），因为额度是按声明值算的。

## 5. 与模型行为的关系：不是模型的错

上一轮我确认过上游是"模型记错自己的覆盖"（它以为还有对象没查）。
但**即使模型判断正确**，只要它用满 6 次执行，运行同样会在 `observe()` 被终止。
所以：

- 上一轮定位的"模型记错覆盖"是**触发时机**（它选择在此时再查一次）；
- **根因是平台**：用满声明额度后无法收尾。

## 6. 建议的修复方向（未实施）

最小改动是**让第 6 次执行完成后的终止走正确的边界**：

- 在 `observe()` 之前判断 `len(r.Actions) >= r.plan.MaxExecutions`，
  若已达上限则直接 `budget_exhausted`（或直接允许一次仅含 `finish` 的模型轮），
  而不是构建快照失败后落成 `observation_context_rejected`。

这样运行能拿到收尾总结，而不是整份报告丢失。
**这属于修正一个错误的边界分类，不新增门、不扩容量、不建调度框架。**

另一个方向是让 `validate()` 的 16 上限与 `max_executions` 协调，
但那会改变上下文容量语义，范围更大。

## 7. 本轮没有改代码

理由：需要先确认修复方向——是"允许用满额度后收尾"（改 `observe()` 的边界判断），
还是"协调 16 与 max_executions"。两者范围不同，且都改变运行时行为，
应当在有明确授权后实施。**本轮只把根因确定并记录。**

## 8. 诚实的限制

- pin 上限 16 与算术是从代码与 `run.json` 推出来的，
  **我没有在运行中直接读出 `len(q.Sources)` 的实际值**（`admissionError` 的日志只留了
  `invalid input`，丢掉了具体 reason——这也是我上一轮建议补可观测性的原因）。
- 种子源数量按"至少 1 个材料"计；实际数量未逐项核对。
- 两次案例都是 cover 目标且都是 4 个派生输入；
  **其他目标在 6 次执行后是否同样触发，未验证**。

原始材料：`work/docs-cover-v3-002/`、`work/docs-cover-v5-001/`（`run.json`、`frozen-plan.json`）、
`internal/contextmanager/fixed_v2.go:157-159, 248-299, 313-347`、
`internal/exportcheck/advance.go:679-686, 854-933`。
