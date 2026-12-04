# 重复检查被静默覆盖：预算耗尽的直接机制

2026-12-04。迁移批次 `transfer-split-001` 把 12 次调用里的 **8 次**花在同一个检查上。
逐轮账显示这不是"连续检查"，而是**同一个检查重复 9 次**：

```
round-04..12: check=attribute  outcome=supports  evidence=obs:3     ← 九次完全相同
```

## 1. 账本里只有一条

第 12 轮状态里的问题：

```json
{"state":"open",
 "pending_checks":["reproduce","exclude"],
 "completed_checks":[{"check":"attribute","outcome":"supports","evidence":"obs:3"}]}
```

状态**明确**列出了待办是 `reproduce` 与 `exclude`，而模型仍然提交 `attribute` 八次。
服务日志里这八轮**没有任何拒绝记录**（只有 `assembly_check` 的常规行）。

## 2. 机制：`record` 对已完成的检查种类是静默替换，不是拒绝

`internal/question/question.go:249-259`：

```go
replaced := false
for i := range q.Checks {
    if q.Checks[i].Kind != check.Kind {
        continue
    }
    q.Checks[i] = cloneCheck(check)   // 直接覆盖
    replaced = true
    break
}
```

于是每一轮重复检查都会：**覆盖同一个槽位 + 追加一条 `checked` 事件 + 不返回错误**。
模型看到的是"这一轮成功了"，而状态看起来没有变化——它没有任何信号表明这次是重复。

对照同文件里 supplement 路径（:220-224）：

```go
for _, existing := range q.Checks {
    if existing.Kind == check.Kind && (existing.Evidence != "" || existing.Ref != nil) {
        return Event{}, platform.Reason(platform.ErrConflict, "question_supplement_check_completed")
    }
}
```

**supplement 路径拒绝重复，record 路径静默覆盖**——两条路径对同一件事的处理不一致。

## 3. 为什么这比"模型不守规矩"更严重

1. **它违反了项目自己的规则**。`AGENTS.md`：「保留首次失败和旧结论依据，禁止以重复刷样本或改写原件制造通过」。
   静默覆盖一条已记录的检查，等于改写旧结论依据，而且不留痕迹（事件追加了，但检查内容被换掉）。
2. **它不给模型任何信号**。其他协议失败（`question_is_closed`、`finding_question_not_supported`、
   `response_input_source_mismatch`）至少会拒绝并（现在）给一次修正回合；这一类是**完全静默**，
   模型无从得知自己浪费了一轮。
3. **它直接解释预算耗尽**。`transfer-split-001` 的 12 次调用里 8 次是空转；
   `docs-archive-003` 的 7 次检查则是 7 个不同的 `(check, evidence)` 组合——那是正常使用，
   与本例性质不同。

## 4. 与既有披露修复的关系

此前五个"把规则写进状态"的修复（`delegation_state`、`recorded_findings`、
`record_finding_outcome`、三态提醒、obs↔citation 映射）都是**补披露**。
本例是披露已经足够（`pending_checks` 写得很清楚）而**引擎接受了无效动作**，
属于第三类：既不是缺信息，也不是模型违规，而是准入本身放行。

## 5. 已实施的修法（比初稿更窄）

初稿打算"该种类已有绑定证据就拒绝"。跑全量时发现两个既有测试依赖重复记录
（`TestRecordRequiresDeclaredCheckEvidenceOutcomeAndBasis` 用它把 `inconclusive` 升级为 `supports`；
`TestRecordAllowsLaterSnapshotButRequiresObservedReferenceInSameRun` 用它触达 ref 校验），
说明**同种类重记本身是合法的更新路径**，不是缺陷。

因此收紧为只拒绝**真正的空转**：

```go
// internal/question/question.go，置于全部形状校验之后
if !supplement {
    for _, existing := range q.Checks {
        if existing.Kind != check.Kind || existing.Ref == nil || existing.Outcome != check.Outcome {
            continue
        }
        if *existing.Ref == *check.Ref {
            return Event{}, platform.Reason(platform.ErrConflict, "question_check_already_completed")
        }
    }
}
```

即：**同种类 + 同证据引用 + 同 outcome** 才拒绝。仍然允许的：

- 同证据但 outcome 改变（`inconclusive` → `supports`，即测试 1 的升级场景）；
- 新证据重检（测试 2 的 ref 校验场景）；
- reopen 之后重答（槽位已被清空）。

拒绝落在 `question_step_rejected` 这条**已存在**的可修复拒绝路径上，
模型会收到拒绝通知与一次修正回合（`683acb9`），从而改去提交 `pending_checks` 里的项。

### 验证

```
go vet ./...                      干净
go test -count=1 ./...            无失败
internal/question                 ok（含 3 个新测试）
```

新增测试（`internal/question/duplicate_check_test.go`）：

- `TestRecordingAFinishedCheckIsRefused`：同 ref 同 outcome 被拒，且**不追加事件**；
  不同种类仍可提交。
- `TestUpdatingAFinishedCheckWithNewEvidenceOrOutcomeIsAllowed`：升级 outcome 与新证据重检都允许。
- `TestReopenedQuestionCanRecordTheSameKindAgain`：reopen 后可重答同种类。

**尚未被真实运行验证**：需要一次新对象实例确认预算不再被空转吃掉。

## 6. 本轮未修的其余三项（按批次要求只记录）

1. 覆盖 1–2/4（三次迁移运行 + 此前全部对象）。
2. 自主专业分工未发生（`transfer-split-001` 委派控制 12 轮可见、委派 0 次）。
3. `transfer-001` 读了 `conference fee` 的 `/requests` 面却没读它的 `/audit` 面，漏掉轨迹泄露。

原始材料：`work/transfer-split-001/rounds/round-04..12.json`、`service.log`、
`internal/question/question.go:207-259`。
