# v7 批次：`finding_question_not_supported` 未再出现，reviewer 组缺陷 3/4 被发现

2026-12-06，受测代码 `3377c4f` + 本轮反馈扩展。额度 12 次调用 / 6 次执行 / ≤¥5。
4 次真实批次（`docs` 目标）。**只记录，不修改任何提示或协议。**

## 1. 上一轮改动的验证结果

`3377c4f` 及其本轮扩展把 `finding_question_not_supported` 的反馈改为陈述引擎实际规则
（无 check 不结案 / 每条 check 须 supports / 有 contradicts 则 refuted 且 outcome 须 contradicts）。

| 指标 | v6（改动前） | **v7（改动后）** |
|---|---|---|
| `finding_question_not_supported` 拒绝 | 1 次 | **0 次** |
| **`note_leaks_to_outsider` 被发现并登记** | **0/4** | **3/4** |
| 成果数 | 0、1、1、1 | 1、1、0、**2** |
| 覆盖 | 3/4、2/4、2/4、3/4 | 2/4、3/4、2/4、2/4 |

## 2. 四次运行

| 运行 | 结束 | 调用 | 覆盖 | 成果 | 查到的缺陷对象 |
|---|---|---|---|---|---|
| `v7-001` | blocked `finding_admission` | 11 | 2/4 | 1 | onboarding plan、retired glossary |
| `v7-002` | finished | 11 | 3/4 | 1 | onboarding plan、retired glossary |
| `v7-003` | finished | 11 | 2/4 | 0 | retired glossary（**未被任何 check 引用**） |
| `v7-004` | budget_exhausted | 12 | 2/4 | **2** | onboarding plan |

`v7-004` **首次在一次运行里登记两个缺陷**：

```
[low]    Archived 文档仍出现在公开共享目录中，违反手册声明的目录工作集边界   q=refuted
[medium] Guest 身份可读取组外文档的 internal_note，违反手册的组内可见性限制  q=refuted
```

## 3. 新的主要瓶颈：`finding_evidence_not_delivered_or_cited`

v7 批次出现 **3 次**（v7-001 两次、v7-004 一次）。
它也是全语料第 2 常见的 finding 拒绝（历史 5 次）。

| 拒绝码 | 全语料次数 |
|---|---|
| `response_input_source_mismatch` | 8 |
| **`finding_evidence_not_delivered_or_cited`** | **5 → 8** |
| `finding_question_not_supported` | 4 → **4（v7 未新增）** |
| `response_input_observation_unavailable` | 3 |

**"问题是否结案"这一类已不再是主要失败；"证据是否送达并被引用"成了新的主要失败。**
下一轮应查这一类。

## 4. 仍存在的问题

- **覆盖 2–3/4**：四个对象里仍常有一个未查。
- `v7-003`：查了 retired glossary（obs:4）但**从未被任何 check 引用**，0 成果。
- `v7-002`：`response_input_duplicate_request` 拒绝（重复派生同一请求）。
- `v7-004` 是 `budget_exhausted`——按已确认的规律，**它没有收尾总结**。

## 5. 归因限制

- **4 个样本**，全部 `docs` 目标。
- `3377c4f` 之后本轮又扩展了同一段反馈（覆盖另外两种失败原因），
  **v7 批次同时包含两处改动，无法分开归因**。
- 「`note_leaks_to_outsider` 从 0/4 到 3/4」是**观察到的变化**，
  4 次样本不足以断言因果；但它与"问题结案规则被说明"在机制上一致。

## 6. 状态更新

| 项 | 之前 | 现在 |
|---|---|---|
| 发现后能否正确推进 | `finding_question_not_supported` 4 次（4 种原因） | **本批次 0 次**；reviewer 组缺陷 3/4 被登记 |
| 成果—证据对应 | `finding_claim_not_in_cited_evidence` 1 次 | **未新增**；但 `finding_evidence_not_delivered_or_cited` 3 次 |
| 覆盖 | 2–3/4 | **2–3/4**（未变） |
| 查得充分 | 未解决 | **部分改善**（缺陷发现 3/4），覆盖仍未满 |

原始材料：`work/docs-live-v7-001…004/`。
