# 输出不可解析：先分清三种"失败"

2026-12-04。上一轮说下一轮先做证据审计再决定动不动"输出不可解析"这一类。审计结果是：
**这一类里混着三种完全不同的东西，其中只有一种是真的模型错误。**

## 1. 审计对象

`invocation_invalid_output` 的五个历史实例 + `docs-rules-003` 的两次：

| 运行 | 内容 | 实际原因 |
|---|---|---|
| `docs-rules-003` round-11 | `finish`，summary = **828 个码点** | 超过 `stepSummaryLimit = 800` |
| `docs-rules-003` round-12 | `finish`，summary = **816 个码点** | 同上（缩小了但仍超） |
| `shared-reports-live-016` round-05 | `record_finding`，1028 字节 | **JSON 本身不合法**（`Expecting ',' delimiter` 在第 1028 字符处） |
| `shared-reports-live-017` round-06 | `record_finding`，1171 字节 | 同上 |

另外三例（live-003/009/013）的计划没有启用修正通道，未逐一取回内容。

## 2. 三种原因，分开处理

1. **长度超限**（rules-003 两次）：内容完全合法，只是收尾陈述比上限多 16–28 个码点。
   而使命本身要求"逐条声明 + 每份文档 + 未覆盖项"，800 码点对这个要求偏紧。
2. **JSON 不合法**（016/017）：`model_finish=stop`、`receipt=complete`、`bytes_seen=byte_length`，
   不是被截断，是模型自己写坏了结构。这一类只能靠修正回合（已存在、一次）或更强的约束。
3. **容量截断**：已由 `budget_exhausted` 单独标注，不属于本类。

## 3. 本轮改动：把收尾上限从 800 提到 1200

`internal/agentruntime/research_step.go: stepSummaryLimit 800 → 1200`（与 `stepThoughtLimit` 一致）。

依据：两次真实运行分别停在 828 与 816 码点，只差 16–28 个码点就完成；
而收尾陈述承担"逐条交代"的验收要求，属于应当更宽的那一类文本。

连带更新两个把旧上限写死的测试：

- `research_step_correction_test.go` 里 829 码点的样例改为 `stepSummaryLimit+29`，与常量同步；
- `output_issue_test.go` 原先用一份**真实历史回复**断言"必须被拒"。上限提高后它已合法，
  因此改为两条断言：历史回复现在通过校验；超过新上限的合成草稿仍得到 `summary_too_long`
  且带上新上限值。

`go build ./...`、`go vet`、`agentruntime` / `exportcheck` / `coreb` 三个包测试全过。

## 4. 没有改的部分

- `stepPayloadBytes = 24000`、`stepThoughtLimit = 1200` 等其余上限未动。
- 第 2 类（JSON 不合法）未改：既有的修正回合每运行一次，本次两次都失败；
  要更强只能再加机制，属于产品决定。
- 判定门槛未动：提高的是"收尾能写多长"，不是"什么算通过"。

## 5. 待验证

- 这次改动还没有真实运行验证。下一批若再遇到"summary 略超"的运行，应能正常收尾；
  若模型把 summary 写到 1200 以上，仍会被拒——那一类届时需要另想办法。

原始材料：`work/docs-rules-003/rounds/round-1[12].json`、
`work/shared-reports-live-01[67]/rounds/`。
