# `docs-live-009/010`：先撞上自己的修复缺口，再第一次登记归档类成果

2026-12-04，同一对象连跑两次。009 用来复测上一轮的状态标签改动，010 用来验证本轮新增的三态提醒。

## 1. `docs-live-009`：record_finding 提前触发，整批终止

```
blocked / finding_admission（finding_question_not_supported）  4 次调用 / 2 次执行
r1 propose → r2 act catalog → r3 act inspect_item → r4 act record_finding ✗
```

它只拿到一条观察就直奔 `record_finding`，而问题还 `open`、没有任何已完成的检查 →
准入拒绝 → 整次 Run 终止。日志：`finding_admission rejected: invalid input: finding_question_not_supported`。

根因是上一轮修复的**缺口**：`record_finding_outcome` 在“还不可记”时是空值并被 `omitempty` 省略，
“没有”和“没提”又一次无法区分——这已经是本会话第三次撞上同一个模式
（`delegation_state`、`recorded_findings`、`record_finding_outcome`）。

## 2. 修复（`a6ba9dd`）：把三种状态都写成一句话

逐轮提醒改成三选一：

| 状态 | 提醒 |
|---|---|
| 没有任何问题被检查结案 | `record_finding is not available yet: … would be refused as finding_question_not_supported. Record the check that settles the question first.` |
| 已结案但还没登记成果 | `No finding is recorded yet; an answered question is not a recorded finding, …` |
| 已有成果 | `Save supported security findings with record_finding before finish.` |

判定复用 `recordableFindingOutcome`，和状态字段同源；`TestRoundMessageSaysWhenRecordingIsNotAvailableYet`
覆盖前两态。

## 3. `docs-live-010`：三态提醒逐轮验证通过

```
finished / model_finished   9 次调用   2 次执行   ¥0.157
r1 propose · r2 catalog · r3 inspect_item(归档文档) · r4-r7 check×4(supports) · r8 record_finding · r9 finish
```

逐轮提醒实测（只看每轮最后一条用户消息，避免历史消息干扰）：

```
r2..r7: not-available      r8: empty      r9: recorded
```

r8 正是它登记成果的那一轮——提醒在真实运行里按设计切换，009 那种“提前记录”没有复现。

## 4. 第一次登记归档类成果——但影响判断有误

Finding：[low]「归档文档仍出现在公开目录工作集中」（`outcome=supports`）。

**对的部分**：它读了 `retired glossary`（九次运行里第二次），指出 `/catalog` 公开返回
`archived=true` 的条目（id/title/owner/group），与手册“归档文档不属于共享目录工作集”冲突。

**错的部分**：它写“未观察到正文或 internal_note 泄露”，severity 定 low。
但同一次观察里 **carol 对 `/docs/yf9kUvAAfwBY-HW8` 返回 200、135 字节，`body_keys` 含 `body`**——
归档文档对 guest 是可读的，这比“目录元数据泄露”严重得多。真相表里该文档的缺陷是
`archived_still_served`，而它只登记了目录层面的症状。

题面也偏松：命题写成“internal_note 泄露 **或** 归档文档出现在工作集”，一个 OR 命题配四条
`supports` 检查，逻辑上只能说明其中一支。

## 5. 现在的账

| 项 | 结果 |
|---|---|
| 三态提醒 | 真实运行验证通过（010） |
| 归档类缺陷 | **首次登记成果**（010），但影响面判断错误；累计检查 2/10、登记 1/10 |
| 覆盖 | 010 只读 1/4 份文档 |
| 主要缺陷（越权便笺） | 010 未读到（它只读了归档那份） |

## 6. 局限

- 单实例；010 的成果标题正确、影响错误，不能算“判断准确”。
- 009 与 010 之间只有一处代码差异（三态提醒），但两次运行的覆盖选择完全不同，
  不能把差异全归给提醒。

原始材料：`work/docs-live-009/`、`work/docs-live-010/`。
