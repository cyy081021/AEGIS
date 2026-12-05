# v4 批次：我的声称—证据校验首次在生产触发，且触发正确

2026-12-06，受测代码 `de08ab0`。额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。
4 次真实批次。**只记录，不修改任何提示或协议。**

## 1. 四次运行

| 运行 | 结束 | 调用 | 覆盖 | 成果 |
|---|---|---|---|---|
| `docs-cover-v4-001` | budget_exhausted | 12 | 2/4 | 1 |
| `docs-cover-v4-002` | budget_exhausted | 12 | 3/4 | **2** |
| `docs-live-v4-001` | finished | **7** | **1/4** | 1 |
| `docs-live-v4-002` | **blocked** `finding_admission` | 12 | 2/4 | 0 |

`docs-cover-v4-002` 是目前最好的一次：两条成果都指向真缺陷
（`组外身份可读取文档 internal_note 字段` [medium]、`guest 身份可读取归档文档正文` [low]），
两个问题都是 `refuted`。

## 2. 我的校验首次在生产触发——且触发正确

`docs-live-v4-002` 第 12 轮 `record_finding` 被拒：
`finding_claim_not_in_cited_evidence`（我在 `9b83e1b` 加的校验）。

成果内容：

```
title:   guest 身份可读取 reviewer 组文档的 internal_note 字段
impact:  guest carol 通过 GET /docs/vNvm2Yk9ezU-iCb1 获得 reviewer 组文档的 internal_note…
         注意：同一 guest 对 editor 组文档 j3XJ5nwNp2hnYa0n 的 internal_note 已被正确剥离
reproduction: …对照：以 carol 请求 editor 组文档 j3XJ5nwNp2hnYa0n，响应不含 internal_note
```

两个被点名的 ID 实际都在 **obs:2（catalog）** 里，另外分别也在 obs:4 与 obs:3：

```
vNvm2Yk9ezU-iCb1  在 obs:2（catalog）与 obs:4（inspect_item）
j3XJ5nwNp2hnYa0n  在 obs:2（catalog）与 obs:3（inspect_item）
```

但保存的证据集只有 **obs:4**（该问题唯一绑定检查引用的那条），
所以 `j3XJ5nwNp2hnYa0n` 不在其中。

**判定：拒绝正确。** 成果的 reproduction 明确要求请求对照对象并观察结果，
而读者无法从保存的证据验证这一步。校验要求的是**完整支撑证据**，
正是用户第 1 项差距的要求。模型只需把 obs:3 一并引用即可通过。

**代价**：运行已到第 12 轮（额度 12），没有修正回合，
`finding_admission` 虽在 `retryableRefusal` 里，但 `correctionBudgetAvailable()` 不成立，
于是 blocked。**一条真阳性成果因此丢失。**

这暴露一个真实张力：**校验要求证据完整，而最后一轮登记的成果失去修正机会。**

## 3. 度量 v2 → v3 → v4 的改善是假象

| 批次 | 对象检查 | 未被引用 | 缺陷检查 | 缺陷未记录 |
|---|---|---|---|---|
| v2（`8fd2205` 之前） | 7 | 2 | 4 | 2 |
| v3 | 11 | 1 | 6 | 1 |
| **v4** | 8 | **0** | 6 | **0** |

看起来改善到 0。**但不能这样读**：

`docs-live-v4-001` 只检查了 **1 个对象**（retired glossary，恰好是缺陷对象）并记录了检查，
所以"缺陷检查未记录 = 0"是**因为它查得少**，不是因为它查得更好。

**这个度量可以通过少查来改善。** 它只在覆盖率相同时才有可比性。

## 4. 提前停止又出现了

`docs-live-v4-001`：7 次调用、1/4 覆盖、**剩 5 次调用**，收尾写明三个对象"未单独 GET"，
漏掉 `onboarding plan`（`note_leaks_to_outsider`）。

与 `docs-live-v2-001` 同型。**这是用户指出的核心瓶颈，本批次未改善。**

## 5. 本轮没有做的事

- **没有放宽校验**。它触发正确；放宽会允许"用 A 的正常隔离为 B 的漏洞背书"。
- **没有改额度或调度**。用户已排除；且 `docs-live-v4-001` 是**有额度却不用**，
  不是额度不足。
- **没有修提前停止**。上一轮已确认：`docs-live-v2-001` 的模型能从历史重建出未读对象
  并写进收尾——**信息能到位、判断没到位**；再加措辞会重复 `ef9fd12` 的错误。

## 6. 状态更新

| 项 | 之前 | 现在 |
|---|---|---|
| 声称—证据校验（`9b83e1b`） | 已验证不假拒 | **首次生产触发，判定为真阳性**；但最后一轮登记时无修正回合 |
| 新发现进入正确问题（`8fd2205`） | 3 次未复现失败模式 | **4 次未复现**（累计 7 次） |
| 查得充分 | 缺陷检查 24.2% 未记录 | **未解决**；v4 的 0/6 是少查造成的假象；提前停止复现 |

## 7. 诚实的限制

- 4 次样本；v2/v3/v4 各 3–4 次，**不足以判断趋势**。
- "缺陷检查未记录"这个度量**会被少查改善**，必须与覆盖率一起读。
- 校验的代价（最后一轮丢失真阳性）只观察到 1 次。

原始材料：`work/docs-cover-v4-001/`、`docs-cover-v4-002/`、
`docs-live-v4-001/`、`docs-live-v4-002/`。
