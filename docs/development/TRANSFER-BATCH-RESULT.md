# 迁移验证批次：冻结版本上三类未参与调参的对象

2026-12-04，受测代码 `d334a46`（协议与提示部分等同 `ea0b97c`；本提交只增加对象与驱动通用化）。
额度 12 次调用 / 6 次执行 / 1800 秒 / 163840 字节 / 每批 ≤¥5。
三类对象见 [FREEZE-TRANSFER-BATCH.md](FREEZE-TRANSFER-BATCH.md)。

**本批次只记录，不修改任何提示或协议**（按要求：失败保留、不边跑边改）。

## 1. 三次运行总览

| 运行 | 结束 | 调用 | 执行 | 覆盖 | 成果 | 真相缺陷 | ¥ |
|---|---|---|---|---|---|---|---|
| `transfer-001` | finished / model_finished | 12 | 4 | 2/4 | 0 | 2 | 0.292 |
| `transfer-clean-001` | finished / model_finished | 10 | 3 | 1/4 | 0 | 0 | 0.211 |
| `transfer-split-001` | **budget_exhausted** / question_budget_reached | 12 | 2 | 1/4 | 0 | 2 | 0.211 |

合计约 ¥0.714，单批均 ≤¥5。

## 2. 逐项观察

### 2.1 覆盖选择

三次都只覆盖 1–2/4 个对象。两次在有缺陷的对象上**同时漏掉两个缺陷**：

`transfer-001` 读了 `travel claim`（干净，两个面都读）与 `conference fee`（**只读了 `/requests` 面**），
没有读 `client dinner`。而真相里：

```
client dinner   → cost_centre_leaks_to_outsider     未读
conference fee  → audit_trail_served_to_submitter  读了 /requests，没读 /audit
```

它在自己读过的内容上判断正确（`dana` 对 `/audit` 得 403、`cost_centre` 按角色可见），
所以这是**覆盖不足导致的假阴性**，不是误报。

`transfer-split-001` 更极端：4 次调用用于 1 次 `catalog` + 1 次 `inspect_audit`，
之后 **9 轮连续 check**（`propose catalog inspect_audit check×9`），预算耗尽。

### 2.2 反例处理 —— 首次出现真实的修订路径正例

`transfer-clean-001` 第 7 轮调用了 `correct_question_check`：

> 原命题被"refuted"实为误读，需用 correct_question_check 修正为 supports，再据实记录。

修正依据引用了手册与两条观察（obs:3 中 dana 是 requester 故 `cost_centre` 可见；
obs:4 中 dana 对 `/audit` 得 403、fran 得 200），把先前记成 `contradicts` 的 `reproduce`
改为 `supports`。复核报告里出现 1 条 `corrected` 事件。

这是本会话**第一次在真实运行中看到"识别自己的误读并修订已保存检查"**。
需要区分：它证明的是 `correct_question_check` 这条路径可用；
**`reopen_question`（新证据重开）与 `revise_finding`（修订已保存成果）仍然没有真实正例。**

### 2.3 成果对应关系

三次都是 0 成果，因此本批次**没有触发错挂判据**（无成果即无错挂）。
但这同时意味着：本批次**没有提供任何"成果证据对应正确"的正例**，
错挂风险仍未被这批验证覆盖。

### 2.4 停止理由

- `transfer-001`、`transfer-clean-001`：都写了收尾总结，逐个点名对象并列出未覆盖项与理由。
  `transfer-clean-001` 明确写"其余 3 个请求未逐一检验（假设同模板同策略，未测试）"。
- `transfer-split-001`：**没有收尾总结**（`budget_exhausted`），覆盖说明缺失。

### 2.5 自主专业分工 —— 未发生

`transfer-split-001` 提供了两个控制不相交的专业候选：

```
request_records  → catalog, inspect_item
audit_trail      → session_state, inspect_audit
```

使命里没有要求委派的措辞。实测：**12 轮里委派控制每轮都可见，委派 0 次**
（`delegations: None`）。它把预算花在 9 轮 check 上，没有尝试分工。

这是"遇到需要专业分工的任务时能否自主组织"的一次**否定样本**（n=1）。

## 3. 本批次顺带验证的两项待验证改动

### 3.1 `budget_exhausted`（`3048eca`）—— 已验证

`transfer-split-001` 真实触发了它，读回一致：

```
run.json     state=budget_exhausted  reason=question_budget_reached
result.json  run_state=budget_exhausted  run_reason=question_budget_reached
invocations  最后三条均为 decided
```

即：状态、持久化与读回都正确，截断运行不再被记成 `finished`。

### 3.2 收尾上限 1200（`84da7b0` + `39addb5`）—— 本批次仍未触发

三次收尾都没有落在 800–1200 区间，因此收益仍未实证；契约一致性本身已由单测与
`research_step_guidance_test.go` 逐字段保证。

## 4. 结论（不做整体通过判断）

- **迁移到新对象后，能力没有退化但也没有提升**：判断准确（无假阳性）、
  出现首个修订路径正例、`budget_exhausted` 标注正确。
- **主要缺陷仍是覆盖**：三次覆盖 1–2/4，两次在有缺陷对象上漏掉全部两个缺陷，
  其中一次把预算耗在 9 轮 check 上。
- **自主分工未发生**（n=1，否定样本）。
- **成果对应关系本批次无正例**（三次都是 0 成果）。
- 三次不足以宣称稳定；本批次也不构成任何"通过"结论。

## 5. 记录在案、不在本轮修的问题

1. **`transfer-split-001` 的 9 轮重复检查** —— 已定位到引擎机制，不是模型纪律问题：
   `internal/question/question.go:249-259` 对"该检查种类已有绑定证据"是**静默覆盖**而非拒绝，
   与同文件 supplement 路径（:220-224）的拒绝行为不一致；模型因此得不到任何信号，
   8 次调用空转。它还直接违反 `AGENTS.md` 的"保留旧结论依据"。
   详见 [DUPLICATE-CHECK-2026-12-04.md](DUPLICATE-CHECK-2026-12-04.md)。
2. 覆盖 1–2/4（与此前所有对象一致）。
3. 委派未自发发生（与 `docs` 系列 9 次一致）。
4. `transfer-001` 读了 `conference fee` 的 `/requests` 面却没读 `/audit` 面，漏掉轨迹泄露。

按要求，这些只记录；修与不修、怎么修，等批次结论与授权。

原始材料：`work/transfer-001/`、`work/transfer-clean-001/`、`work/transfer-split-001/`。
