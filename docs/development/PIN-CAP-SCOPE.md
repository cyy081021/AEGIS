# pin 上限问题的精确范围，与一处可观测性补强

2026-12-06。**外部模型调用 0**。
本文件补全 `OBSERVATION-CONTEXT-DIAGNOSIS.md` 标为"未验证"的两项：
其他目标是否同样触发，以及上限常数 16 的依据。

## 1. 上限 16 是既定容量常数，不是随意值

`internal/contextmanager/fixed.go:202`：

> At most 16 pinned passages, from immutable bodies up to the encoder's 32 KiB limit.

同一常数在 `artifact_binding.go:23`（每绑定 16 个输入）、
`experiment_evidence.go:102`（每次实验 16 个 run）里一致出现。

**所以抬高它属于"扩容量"——已排除。**

## 2. 全语料范围：100 次运行里只有 2 次超限

pin 数 = 有观察的 action × 2 + 派生输入数 + 1（种子材料）。

| 类别 | 次数 |
|---|---|
| 最后一次执行后 pin 数 **超过** 16 | **2** |
| pin 数恰为 16（再一轮就会超） | 0 |
| 达到声明执行额度的运行 | 10 |

超限的两次：

```
docs-cover-v3-002  declared=6 completed=6 derived=4 pins=17  blocked observation_context_rejected
docs-cover-v5-001  declared=6 completed=6 derived=4 pins=17  blocked observation_context_rejected
```

其余达到声明额度的运行**都是 `declared=4`、pins 11–12**，安全：

```
docs-live-001 / 004 / 006、shared-reports-live-007、
shared-reports-narrow-007 / 021 / 023 / 024   全部 declared=4, pins 11–12
```

## 3. 所以问题特定于当前冻结的 6 次执行额度

历史额度是 4 次执行（`BudgetLimits` 注释：省略声明时保持 1-4 / 1-2 / 20-300）。
`56730cb` 之后冻结为 **12 调用 / 6 执行**。

**6 次执行的额度只在少数运行上用过**，而它的 plan 形状
（catalog + session_state + 4× inspect_item = 2 基线 + 4 派生）
在第 6 次执行后正好是 `12 + 4 + 1 = 17` pins。

## 4. 一个真实的张力：使命要 6 次，容量只支持 5 次

`cover` 使命要求「逐份文档给结论」，目录有 4 份文档，
加上 catalog 与 session_state 两个基线控制，**需要 6 次执行**。
而 pin 容量在该形状下只支持 **5 次**（`10 + 3 + 1 = 14`，第 6 次后 17）。

**这不是可以静默消解的**：降额度会让使命做不到逐份结论；
抬上限属于已排除的扩容量。**需要你来定方向。**

## 5. 更大的缺口：终止的运行没有收尾总结

| 结束状态 | 运行数 | 有 finish 轮 | 有非空总结 |
|---|---|---|---|
| finished | 50 | 49 | 49 |
| **budget_exhausted** | **6** | **0** | **0** |
| **blocked** | **44** | **1** | **1** |

**运行一旦不能继续，平台不会给它一次收尾轮。**
这意味着「说明实际研究、覆盖与局限」在 50/100 次运行里无法完成——
比 pin 上限问题范围大得多。

**把 `observation_context_rejected` 改成 `budget_exhausted` 救不回报告**：
两条路都没有总结。上一轮我建议的"修正边界分类"只修正分类，不恢复交付。

## 6. 本轮实施的一处改动（不改变任何判定）

`advance.go` 在快照冻结被拒时记录 pin 组成：

```go
log.Printf("research run %d: observation context freeze refused with %d pins (actions=%d, declared max_executions=%d): %v", ...)
```

理由：裸 `platform.ErrInvalid` 的 `%v` 只打印 `invalid input`，
两次运行因此丢失且只能靠从 run 文件反推。**只记录，不改判定、不改分类、不改容量。**

验证：`go build ./...`、`go vet ./internal/exportcheck/`、`go test ./...` 全树无失败。

## 7. 需要你定的两件事

1. **6 次执行额度 vs pin 容量 16**：降额度（使命做不到逐份结论）、抬上限（已排除）、
   或在准入时按 pin 容量拒绝第 6 次执行（分类正确但仍无总结）。
2. **终止时是否给一次收尾轮**：这会让 50/100 次运行从"无报告"变成"有带局限的总结"，
   但它改变终止语义，且每次终止多一次模型调用。

## 8. 诚实的限制

- pin 组成仍是**推算**（有观察的 action×2 + 派生输入 + 1 种子），
  与四个观测点一致；**运行时读数要等下一次发生**——本轮的日志改动就是为此。
- 种子源按 `material: 1` 计；`artifact: 6` 是否进入 pin 集合未确认。
- 100 次语料里只有 2 次触发，**样本极小**。

原始材料：`work/*/result.json`、`work/*/run.json`、`work/*/frozen-plan.json`、
`internal/contextmanager/fixed.go:94, 202`、`fixed_v2.go:157-159`、
`internal/exportcheck/advance.go:927-936`。
