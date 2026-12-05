# v8 批次：证据引用拒绝 3 → 0，并首次观察到 `revise_finding` 尝试

2026-12-06，受测代码 `4c70ad7`。额度 12 次调用 / 6 次执行 / ≤¥5。
4 次真实批次（`docs` 目标）。**只记录，不修改任何提示或协议。**

## 1. 上一轮改动的验证结果

`4c70ad7` 给 `finding_evidence_not_delivered_or_cited` 的拒绝反馈补上
「必须引用提出问题的那条源；从观察提出的问题要引那条观察」。

| 指标 | v7（改动前） | **v8（改动后）** |
|---|---|---|
| `finding_evidence_not_delivered_or_cited` | **3 次** | **0 次** |
| blocked 运行 | 1 | **0** |
| 查了缺陷对象的运行 | 3/4 | **4/4** |
| 登记成果 | 4 条 | 4 条 |
| 覆盖 | 2/4、3/4、2/4、2/4 | 2/4、2/4、2/4、3/4 |

**目标拒绝码从 3 次降到 0 次，且没有出现新的 finding 拒绝。**

## 2. 四次运行

| 运行 | 结束 | 调用 | 覆盖 | 成果 |
|---|---|---|---|---|
| `v8-001` | finished | 12 | 2/4 | 1（归档文档仍在共享目录，q=answered） |
| `v8-002` | budget_exhausted | 12 | 2/4 | 1（归档文档对非所有者 guest 可读，q=refuted） |
| `v8-003` | finished | 9 | 2/4 | 1（Archived 文档仍在公开目录且 guest 可读，q=refuted） |
| `v8-004` | finished | 11 | 3/4 | 1（guest 可读 reviewer 组 internal_note，q=refuted） |

**每个运行都登记了一条成果，全部指向真缺陷。**
但 truth 里有两个缺陷，每个运行只查了其中一个——**另一个缺陷 4/4 未被发现**。

## 3. 首次观察到 `revise_finding` 尝试

`docs-live-v8-004` round-10 调用了 `revise_finding`——**"修订已保存成果"至今没有真实成功正例，
这是第一次尝试**。

它的推理是**正确的**：

> obs:6 显示 editor 组文档对 carol 正确剔除了 internal_note，而 obs:3 的 reviewer 组文档未剔除
> ——泄露随文档/组变化，Finding 1 的 claim 需收窄为 reviewer 组文档。

被拒：`finding_revision_requires_new_observation`。

## 4. 拒绝是正确的，指引也已准确

`sameEvidenceReassessment`（`finding_revision.go:293-297`）要求：

```go
args.Disposition == "revised" && args.Assessment != nil &&
args.Assessment.QuestionOutcome == previous.Assessment.QuestionOutcome &&
previous.Question != nil && reflect.DeepEqual(previous.Question, freezeFindingQuestion(q))
```

模型**只发了 `reason`，没有 `assessment`**；而且问题在成果保存后（round 5）又加了两条 check
（round 7 `exclude/inconclusive`、round 9 `attribute/contradicts`）——**问题已变**。

`finding_revision.go:469` 的指引明确写着正确路线：

> New evidence: use reopen_question {question_key,evidence,reason}, cite the new
> delivered observation, then check it. … revised needs a complete record_finding
> assessment consistent with the current question.

**模型有新的观察（obs:6）却跳过了 `reopen_question`。**
指引已送达且准确——**这是序列判断错误，不是披露缺口，本轮不改。**

## 5. 本轮没有改动

- **没有给这个拒绝加反馈**。指引已经说明正确路线；再加一句是第三次在无证据情况下加措辞。
- **没有改覆盖**。v8 覆盖 2–3/4，与 v6/v7 持平。

## 6. 状态更新

| 项 | 之前 | 现在 |
|---|---|---|
| `finding_question_not_supported` | v7 **0 次** | 保持 0 次 |
| `finding_evidence_not_delivered_or_cited` | v7 **3 次** | **v8 0 次** ✓ |
| 修订已保存成果（`revise_finding`） | 0 次尝试 | **首次尝试**（v8-004），被拒且拒绝正确 |
| 覆盖 | 2–3/4 | **2–3/4**（未变） |
| 缺陷发现 | v7 3/4 运行 | **4/4 运行各登记 1 条**；但**第二个缺陷 4/4 未发现** |

## 7. 诚实的限制

- **4 个样本**，全部 `docs` 目标。
- 「第二个缺陷 4/4 未发现」与 v7 的「reviewer 组缺陷 3/4 被发现」不矛盾——
  v7/v8 各运行查的缺陷对象不同；**每个运行都只查一个缺陷对象**是共同现象。
- `revise_finding` 的拒绝分析基于 1 个案例。
- 本轮**没有**跑验证新改动——因为本轮没有改动。

原始材料：`work/docs-live-v8-001…004/`、
`internal/exportcheck/finding_revision.go:180-211, 293-297, 469`。
