# 核对本轮修复与三条勘误

2026-12-05。基线 `287c0a2`，本轮改动未提交。我逐条用原件核对，不直接接受结论。
**外部模型调用 0 次**（另有 v5 冻结预算批次另行记录）。

## 1. 跨轮重复检查漏拦 —— 成立，且正是我 `81202e0` 的漏洞

我的窄判据比较整个 `EvidenceRef`：

```go
if *existing.Ref == *check.Ref { refuse }
```

但投递会重绑 `InvocationID` 与 `SnapshotID`，所以**同一 observation 的同一字节区间再次送达后
`Ref` 不相等**，可以重复登记相同检查与相同结论。

修复改用 `sameSourceRange`（来源种类、ID、版本、字节区间、摘要），并先执行当前轮送达与
project/run 校验再去重；拒绝后不改原检查、不加审计事件。

**这条修正了我此前"生产未验证"的判断**：不是"未验证"，而是**确实有漏拦**。

## 2. 两层工具复用规则冲突 —— 成立

`coreb` 系统提示仍要求"已用控制一概不得重复"，与应用层允许 `response_input` 换对象矛盾。
新增 `research-step` prompt profile **v5** 统一两层；`integration/http_identity_deepseek.py:113`
已选 `prompt_profile_version: 5`。

注意 GPT 指出的边界：**恢复旧 v4 Manifest 不会自动获得修复**，须由驱动创建新 Manifest。

## 3. 三条验收勘误 —— 全部核实成立

### 3.1 `transfer-clean-001` 的"修订"不是正确自我纠错，而且比这更糟

我此前把它记为"首次出现真实修订正例"。核对原件：

**命题原文**（账本最终记录）：
> 费用审批服务对 /requests/{id} 的 cost_centre 字段和 /audit/{id} 的访问控制符合手册声明：
> **submitter 看不到 cost_centre**，也拿不到审计轨迹。

**原始观察**（obs:3 = exec 2 = `travel claim`）：
```
dana(submitter): 200  keys=[amount, category, cost_centre, id, requester, stage, title]
fran(auditor):   200  keys=[同上]
```

dana 是 submitter，**拿到了 `cost_centre`**。命题原文"submitter 看不到 cost_centre"是全称断言，
被这条观察直接反驳。

模型的修正动作是 `correct_question_check{check: reproduce, outcome: supports}`，
理由是「dana 是 requester，返回 cost_centre=CC-100 符合声明」。

**这只说明手册允许 requester 查看，并不能让命题原文成立。**
命题从未被修改（没有修改命题的机制，只有 `reopen_question`），
所以账本最终记着 `answered / supports`，而它自己引用的 obs:3 反驳命题原文。

结论：这不是"识别误读并修订"，而是**把结论改成符合预期，而命题本身仍被合法反例反驳**——
修订让记录变得**更**错，不是更正。

**我的记录相应更正**：证据反馈一项中"识别自己误读并修订已保存检查"**没有正例**，
反而有 1 个反例（修订方向错误）。

### 3.2 `docs-cover-001` 计数

实际：`model_calls=12`、`tool_executions=5`（`catalog` + 4 次 `inspect_item`）、1 条成果。
我此前写"6 acts + 4 checks + 1 propose + 1 finish"——把 `record_finding` 算成了第 6 个 act，
但它不产生 Action。正确拆解是：

```
5 次执行 + 4 次 check + 1 次 propose + 1 次 record_finding + 1 次 finish = 12
```

`COVERAGE-ARITHMETIC.md` 的最小预算算术（11 次）仍成立，docs-cover-001 用掉的那 1 次余量
正是 `record_finding`。**算术结论不变，标签要改。**

### 3.3 `docs-rules-002` 不是正常 finish

实际：`run_state=blocked` / `question_step_rejected`，日志为
`check rejected: state conflict: question_is_closed`，0 成果，**无收尾总结**。
它读了 4 个对象，但不能记作"正常完成"。

## 4. 另有两条我此前表述不准，采纳更正

- **"说明了遗漏就算覆盖合理"要撤回**：遗漏披露真实、预算数字真实，与研究面选择合理、
  覆盖充分、分析深入是**分开**的两件事。我上一轮把判据 (a) 记成"12/12 满足"，
  只证明了"披露真实"，没有证明"覆盖合理"。
- **资源 ID 正则只作事后辅助**，不作通用语义准入门；本轮没有实施这个门。
  我此前把它列为"唯一一类证据关系错误的判据、已验证可实施"，需要降级为事后辅助。

## 5. 我接受这些更正，并撤回三处自己的结论

| 我此前的记录 | 更正后 |
|---|---|
| `transfer-clean-001` 是首次真实修订正例 | **修订方向错误**，让记录更错；无正例 |
| 判据 (a)"解释遗漏与停止依据"12/12 满足 | 只证明**披露真实**；与覆盖合理是两件事 |
| 资源 ID 判据"可作准入门实施" | 只作**事后辅助**；未实施、也不应作通用语义门 |

## 6. 仍然成立、不受本轮影响

- 错挂（`docs-rules-003`）：成果声称的现象与其正式证据不对应，**仍未解决**。
- 自主专业协作：0 次自发，**仍未解决**。
- 换对象后的研究深度：**仍未解决**。
- 工程通过不能抵消以上三项。

原始材料：`work/transfer-clean-001/`、`work/docs-cover-001/`、`work/docs-rules-002/`、
`docs/development/RESEARCH-ROUND-REPAIR-2026-12-05.md`。
