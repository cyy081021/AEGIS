# `docs-live-006`：规则改对了，撞上了自己的字节上限

2026-12-04，`docs-live@1`，代码含 `ef9fd12`（重写“同名控制可否再跑”那句）。
对象与真相表同 [DOCS-OBJECT-LIVE-2026-12-04.md](DOCS-OBJECT-LIVE-2026-12-04.md)。
上一轮是 [DOCS-LIVE-005-NO-FINDING.md](DOCS-LIVE-005-NO-FINDING.md)。

## 1. 运行事实

```
state=blocked  reason=invocation_input_rejected
model_calls=9 / 14      tool_executions=4 / 4      第 10 轮未发出
动作：catalog → session_state → inspect_item ×2（review checklist、roadmap draft）
第 10 轮 invocation 状态=input_rejected，capacity_status=profile_byte_limit，provider_dispatch=null
```

前 9 轮实际发出的消息大小（上限 81,920）：

```
r1 28,259  r2 31,750  r3 40,921  r4 42,965  r5 45,335
r6 48,009  r7 57,861  r8 68,458  r9 71,679   ← 已达 87%
```

第 10 轮在组装阶段就被自己的档案字节预算拒了，没有产生容量数字、没有派发、没有 provider 交互。

## 2. 改动确实起效了

- 上一轮（005）只跑 1 次 `inspect_item`，`session_state` 之后就读不动了；本轮跑了 **2 次**，
  第 9 轮还在继续派发下一次同控制请求。那句“该控制只能跑一次”的误读没有了。
- 5 轮内出现了第二个 `propose`（第 5 轮），也就是它自己分成了两个问题域，不是一路走到底。

## 3. 仍然没读到缺陷

两次检查落在 **review checklist** 与 **roadmap draft**——两份都是干净文档
（`same_body` 分别 true/false，都没有越权字段）。带缺陷的 onboarding plan
（reviewer 组越权给 note）与 retired glossary（archived 仍可读）一次都没读到，
第 10 轮本想继续，被字节上限截断。

## 4. 本轮真正的结论：额度对不齐

计划给的是 14 次模型调用、4 次执行、81,920 字节单次输入。
实测每轮大约增长 3–10 KB，第 9 轮已到 71,679 字节，第 10 轮就超了。
也就是说**字节预算是先绑住的那个限制**，14 次调用的额度在中型对象上根本用不到。
这不是研究失败，是容量截断——按 `ACCEPTANCE-RESEARCH-2026-12-02.md` 的规定，
被输入上限终止的运行不能算通过，只能如实记为未完成。

处理方式上没有为了“让它发出去”而临时抬高上限（计划里明确禁止）。
要做完整批次，需要重新冻结一对相互匹配的额度，二选一：

1. 把 `max_model_calls` 降到字节预算支撑得住的轮数（约 9–10 轮），额度不再虚设；
2. 或者提高单次输入上限，同时确认提供方上下文放得下（本轮 r9 已 71.7 KB，
   再提高就要先量清楚 `deepseek-flash` 的实际窗口）。

另外一点值得记：字节紧张时**检查顺序就是覆盖**。本轮把两次执行花在两份干净文档上，
带缺陷的两份排在后面，于是截断时一无所获。若要在这个额度下拿分，
先看目录里 `archived=true` 这类元数据异常项更划算——但这是模型自己的分诊判断，
本轮没有、也不应该用提示词去规定顺序。

## 5. 局限

- 只有一次实例，不能说明“改一句规则就稳定多跑一次控制”。
- 第 10 轮的实际字节数没有落盘（拒绝发生在组装阶段），71,679 是最后一次成功记录。
- 本轮 0 Finding 不能解读为对象干净：两份缺陷文档从未被读。

原始材料：`work/docs-live-006/`（`rounds/round-01..10.json`、`execution-0*`、`service.log`）。
