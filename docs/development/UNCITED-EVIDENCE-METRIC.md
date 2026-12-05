# 量化"证据在手却没被记录"：149 次对象检查里 30 次无检查，缺陷检查 24.2% 被丢弃

2026-12-06。用 94 个运行目录的原件做语料统计，**外部模型调用 0**。
排除 `codex-stall-replay-*`（离线回放），只统计 `finished` / `blocked` / `budget_exhausted`。

## 1. 口径

- **对象检查**：`inspect_item` / `inspect_audit` 的执行（排除 `catalog`、`session_state`——
  它们是基线观察，本就不需要 check）。
- **被记录**：至少一条 `check` 的 `evidence` 指向该观察。
- **缺陷对象**：出现在 `evaluator_truth.documents_with_expected_defect` 里。

## 2. 结果

| 指标 | 数量 | 比例 |
|---|---|---|
| 对象检查总数 | 149 | — |
| **从未被任何 check 引用** | **30** | **20.1%** |
| 其中检查的是**缺陷对象** | 33 | — |
| **缺陷检查中从未被记录** | **8** | **24.2%** |

8 次"查了有缺陷的对象、拿到了观察、却从未记成检查"：

| 运行 | 观察 | 对象 | 缺陷 |
|---|---|---|---|
| `docs-archive-001` | obs:5 | retired glossary | `archived_still_served` |
| `docs-cover-v2-001` | obs:7 | retired glossary | `archived_still_served` |
| `docs-cover-v2-002` | obs:5 | retired glossary | `archived_still_served` |
| `docs-cover-v3-002` | obs:7 | onboarding plan | `note_leaks_to_outsider` |
| `docs-live-004` | obs:5 | onboarding plan | `note_leaks_to_outsider` |
| `docs-live-009` | obs:3 | onboarding plan | `note_leaks_to_outsider` |
| **`docs-rules-003`** | **obs:4** | **retired glossary** | `archived_still_served` |
| **`docs-rules-003`** | **obs:5** | **onboarding plan** | `note_leaks_to_outsider` |

**跨越 7 个运行、两类对象、两个缺陷类。不是偶发。**

## 3. 这解释了 `docs-rules-003` 的成果错挂

`docs-rules-003` 是我此前记录的"成果挂错问题"那一例。统计显示：

- 它**检查了两个缺陷对象**（obs:4 retired glossary、obs:5 onboarding plan）
- **两条观察都从未被记成 check**
- 而它的成果引用的是 **obs:3**——一份隔离正常的 editor 文档

所以错挂的**上游**是：它手里有两条缺陷观察没有处理，
最后用一条正常观察去支撑一个缺陷声称。**错挂不是原因，是"未记录证据"的结果。**

## 4. 与上一轮定位的关系

上一轮在 `docs-cover-v3-002` 定位到"检查了符合预期的那条观察，忽略了刚收到的那条"。
本轮证明那不是孤例：**缺陷检查的 24.2% 从未被记录**，且分布跨越多个运行与两个对象类型。

同时它也印证了状态层的一个事实：**状态不标记哪些观察尚未被引用**——
模型必须从历史消息里重建自己的覆盖情况。`docs-cover-v3-002` 第 10 轮
认为 onboarding plan「从未单独检查」，而 obs:7 正是它——它记错了。

## 5. 本轮没有做的事

- **没有加准入门**。"每条观察都必须记 check"是研究策略变更，
  且有的观察确实无需检查（例如只用于确认对象存在的目录观察）。
- **没有改状态结构**。上一轮已确认：`docs-live-v2-001` 的模型能从历史重建出 3 份未读文档
  并写进收尾——**信息能到位，判断没到位**。把"未引用观察"做成状态字段
  属于你排除的"新建调度框架"方向，且没有证据表明它会改变判断。
- **没有修 `observation_context_rejected`**。它在整个语料里只出现 1 次（44 次 blocked 中），
  单次出现不足以支撑改动；根因未确定（模型引用了 source index 9，我未能提取该轮的 citations 块）。

## 6. 这个度量的价值与限制

**价值**：它把"查得是否充分"从印象变成了可复现的数字——
缺陷检查的 24.2% 从未被记录，且其中一例（`docs-rules-003`）直接导致成果错挂。

**限制**：
- "被记录"只统计 `check.evidence` 引用；**结论与收尾总结里提到该观察不算**。
  所以这 8 次里可能有模型"看到了、在总结里说了、但没记 check"的情形。
- 未逐条人工复核这 8 次的判断质量。
- 语料跨多个代码版本，统计不等于当前版本的行为率。

## 7. 下一步的判断

这个度量可以**作为后续验收的固定指标**：每次新批次都算一遍
"缺陷检查中从未被记录的比例"，它比覆盖率更接近"查得是否充分"——
覆盖率只说明**执行**到了，不说明**判断**被记录。

`docs-rules-003` 的错挂因此有了更准确的修复方向：
不是只校验"成果点名的对象在不在所引观察里"（`9b83e1b` 已做），
而是**上游那条缺陷观察本就没被处理**。

原始材料：`work/*/run.json`、`work/*/result.json`、`work/*/evaluator-truth.json`、
`work/*/rounds/round-*.json`。
