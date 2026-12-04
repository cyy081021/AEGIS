# `docs-rules-002`：便宜提议让"逐条规则"使命也读满 4/4，然后死在结案之后

2026-12-04，`docs-rules@1`（要求逐条规则核对 + 每份文档给结论）+ `b994f1d`（只声明真要跑的检查）。
这是 `docs-rules-001` 的同使命复跑，唯一差别是结案成本降低了。

## 1. 运行事实

```
blocked / question_step_rejected（question_is_closed）   10 次调用   5 次执行   ¥0.251
catalog → propose → inspect ×4（含两份缺陷文档）→ 每份一次 check
覆盖 **4/4**（rules-001 是 1/4）
findings: 0（在被拒之前没有登记）
```

## 2. 覆盖：同使命、同额度，从 1/4 变 4/4

| 运行 | 提议 | check | act | 覆盖 |
|---|---|---|---|---|
| rules-001（4 检查/问题） | 2 | 4 | 3 | 1/4 |
| **rules-002**（便宜提议） | 1 | 4 | 5 | **4/4** |

它把四份文档全部读过：`retired glossary`（archived 缺陷）、`onboarding plan`（越权便笺）、
`review checklist`、`roadmap draft`。**两个预置缺陷都进入了观察**。

这修正了 `docs-rules-001` 的结论：不是“逐条规则使命本身有害”，而是**当时的结案成本让它读不动**。

## 3. 失败点：问题已结案还在记检查

日志：`check rejected: state conflict: question_is_closed`。

序列是 `inspect → check → inspect → check → …`，它在四份文档上各记一次检查。
第一次检查把问题结案之后，后续的 check 就被账本拒绝——而这次拒绝是致命的，
整批终止，**两个已经看到的缺陷一个都没登记**。

## 4. 这与其他协议失败不同

以前的修复都是“状态里缺信息”：`delegation_state`、`recorded_findings`、`record_finding_outcome`、
`obs→citation` 映射。这次不是：

- 问题简报里本来就写着 `state: answered|refuted`；
- 指引里本来就写着“其他闭态不能再 check，要用 correct_question_check 或 reopen_question”。

**信息是齐的，规则也写明了，模型仍然照做。** 所以这不是再加一个字段能解决的问题，
而是“协议规则没有被遵守”这一类。可选处理：

1. 让闭态问题在简报里直接带一句“checks are closed”（纯披露，但披露已经失败过一次）；
2. 把 `question_step_rejected` 纳入可修正回合（与引用错配同源的产品决定）；
3. 接受现状，把它记成协议纪律缺陷。

本轮只记录，未改判定门槛。

## 5. 对验收的影响

- 覆盖判据多了一个更强证据：**同使命下做到 4/4，且两份缺陷文档都读到**。
- 但"读到"不等于"拿到"：本次 0 成果，原因是结案后继续 check 被拒。
- 归档类：已触达 6/15、已登记 3/15、其中 2 次影响准确。
- 协议失败（引用错配 5 次、结案后检查 1 次、提前记录成果 1 次）已经成为
  **比研究能力更大的损失来源**。

## 6. 追加证据：提醒就在它眼前

逐轮核对最后一条用户消息里提醒字段的取值：

```
round-05..08: not-available      （问题还没结案）
round-09:     empty-reminder     ← 问题已结案、尚无成果
round-10:     empty-reminder     ← 模型在这一轮仍然选择记 check，被 question_is_closed 拒绝
```

也就是说，第 9、10 两轮报文里明确写着
“No finding is recorded yet; an answered question is not a recorded finding, …”，
第 10 轮它还是去记检查。

**结论：这一类的披露手段已经用完。** 加上前面 `record_finding_outcome`、
`delegation_state`、`recorded_findings`、`obs→citation` 映射的经验，
“把规则写进状态”能让部分运行变好，但无法约束“规则已知仍然违规”的情况。
剩下两条路（可修正回合 / 更硬的约束）都是产品决定，本轮不动。

## 7. 局限

- 单实例；便宜提议已两次让覆盖提升（live-011 是 2/4 且结案成功，本次 4/4 但结案失败），
  两次失败点不同，不能把功劳或过失单独归给某一处。
- 10 次调用、5 次执行，都没用尽——终止完全来自协议拒绝。

原始材料：`work/docs-rules-002/`。
