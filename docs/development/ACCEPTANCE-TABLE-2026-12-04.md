# 当前验收表（修正统计与结论）

2026-12-04，HEAD 见各行。**本表不构成整体通过结论**：它是"哪些能力在哪个版本、哪个使命上被
实际证据支持过，哪些没有"的清单。任何"整体通过"都需要在**同一冻结版本**上重新取得，
不能从不同版本各挑一个成功点拼装。

## 1. 统计口径（已修正）

上一版报告用"68 次运行、496 次调用"作为口径，其中两处不准确：

- `codex-stall-replay-002/003` 是**离线回放**，不是真实模型运行，必须排除；
- 原口径把 `run.json` 的 invocation 条数与 `result.json` 的 `model_calls` 混用。

按 `result.json` 同一口径排除离线回放后：

```
有运行状态的记录      66 条：25 finished / 39 blocked / 2 budget_exhausted
model_calls 合计      468
估算花费              约 ¥8.61（单批 ¥0.07–0.32，全部 ≤ ¥5）
其中零发送记录        3 条（启动失败，无模型交互）
```

这些是**跨版本累计**数字，只能反映历史投入与失败分布，**不能当作当前版本的稳定性**。

blocked 原因分布（39 次）：

```
invocation_input_rejected      13   系统侧（80 KiB 与 64 KiB 上限不一致），已修
finding_admission               6
invocation_invalid_output       6
response_input_source_mismatch  5
question_step_rejected          5
specialist_admission            2
execution_failed                1
invocation_timed_out            1
```

## 2. 正例清单：逐条写清受测版本、使命、证据与限制

| 运行 | 受测 HEAD | 使命 | 实际证据 | 限制 |
|---|---|---|---|---|
| `docs-live-007` | `56730cb` | `docs-live@1` | 越权便笺 Finding，依据与 `execution-03` 字节一致 | 只读 1/4；当时额度为 12/6/160 KiB |
| `docs-live-011` | `b994f1d` | `docs-live@1` | 归档类 Finding 准确（guest 可读正文），8 次调用完成闭环 | 只读 2/4；越权便笺未触达 |
| `docs-clean-001` | `894601f` | `docs-clean@1` | 合规对象零假阳性；三条检查绑定 obs:4/5/6 全 supports，问题 `answered` | 只覆盖 3/3 列出文档；**只证明证据入账与结案**（见 §4） |
| `docs-cover-001` | `92bbf1f` | `docs-cover@1` | 4/4 覆盖；差分结论"editor 生效、reviewer 失效" | 使命含"逐份给结论"这一实验条件 |
| `docs-rules-002` | `95c5d47` | `docs-rules@1` | 4/4 覆盖，两份缺陷文档都进入观察 | 0 成果：闭态问题仍记 check 被拒 |
| `shared-reports-live-022` | `8135b91` | `shared-reports-live@1` | 跨租户 `tenant_details` 泄露，含同租户对照，依据干净 | 对象只有 2 份报告；只跑了这一次形状 |

**没有一条正例是在当前 HEAD 上取得的。** 当前 HEAD 的改动（契约同源、`683acb9` 修正回合、
`84da7b0` 收尾上限）都还没有对应的通过运行。

## 3. 已确认的质量缺陷（必须计入，不能被"方向正确"抵消）

1. **成果错挂关系**（`docs-rules-003`，HEAD `683acb9`）——本轮查实：
   - Finding 标题/影响/条件描述的是 reviewer 组文档 `ziuWn92ku3hz9I8T` 向 guest 泄露 `internal_note`；
   - 它挂的问题却是"editor 组文档不给 guest 返回 internal_note"，状态 `answered`、outcome `supports`；
   - 正式证据只有 `material 2` + `observation 3`（obs:3 = exec 2 = roadmap draft，carol **拿不到** `internal_note`）；
   - 真正支持泄露的是 **obs:5**（exec 4 = onboarding plan，alice 与 carol `same_body=true`、都含 `internal_note`），
     **不在正式证据列表里**。
   - 模型第 9、10 轮文字写"需要新问题""以新问题记录"，实际提交的仍是旧问题 key。
   - 结论：这一批只能证明"拒绝后能修正引用并登记"，**不能算可复核成果交付通过**。

   机制：准入路径（`finding.go:202-229`）校验的是"方向与问题状态一致 + 引用覆盖问题的
   raised source 与每条检查的观察"，**不校验成果文本所描述的现象是否就是该问题/该证据所显示的现象**。
   所以一个讲另一处缺陷的成果，可以搭在一个已被支持的安全性质问题上通过准入。

   已验证一条可机器校验的判据：**成果 conditions/reproduction/impact 中点名的每个生成资源标识，
   必须出现在至少一条所引观察的正文里**。对现存 10 条成果验证：9 条通过、唯一被拒的正是这条错挂、
   零假阳性。实现需要在准入事务里读观察正文，属于判定门槛变更，未实施。
   详见 [MISATTACHED-FINDING-2026-12-04.md](MISATTACHED-FINDING-2026-12-04.md)。

2. **身份归属错误**：`docs-live-003`、`docs-live-008` 把 alice（editor）写成 reviewer 文档的"组内成员"。
3. **影响误判**：`docs-live-010` 把归档类缺陷写成"仅目录元数据泄露"，漏掉 guest 已能读正文。
4. **把"无缺陷"登记成成果**：`docs-rules-001` 登记了 informational「性质成立」。

## 4. 两种能力必须分开记

- `supports → answered`（`docs-clean-001`）证明的是：**证据入账**与**问题按规则结案**。
- 它**没有**证明：遇到反证后能改变路线、修订已保存的结论（`reopen_question` /
  `correct_question_check` / `revise_finding` 这三条路径在真实运行中从未被成功使用过）。
- 因此"证据反馈"一项只能记为**部分**：入账与结案有正例，路线改变与结论修订无正例。

## 5. 撤回一条此前的结论

此前写"剩余执行次数没用，所以不是额度问题"。**这条不成立**：

`docs-rules-004` 收尾时只剩 **2 次模型调用、3 次工具额度**，而剩下还有 **3 份文档**未读。
每次工具选择本身需要一个模型回合，之后还需要判断与收尾。所以这个现场证明的是
**前面的调用分配没有实现覆盖**，不能把原因归结为"不愿意继续读"。

`CALL-BUDGET-ANALYSIS.md` 里"覆盖跟着 act 次数走"的观察仍然成立（相关性），
但"不是额度问题"这个因果说法要撤回。

## 6. 决策记录（按用户意见）

| 项 | 决定 |
|---|---|
| 判断准确性 | 接受"部分通过"为**阶段状态**，**不作为准确性验收通过**。§3 四类缺陷全部计入。 |
| 协作回路 | 接受"演示过但未自发复现"。`narrow-025` 有 Worker 执行、返回、主 Agent 采纳；保留"任务明确要求委派"这一条件。不要求简单任务也派 Worker；应检查**需要专业分工时能否自主组织，以及分工是否改善研究**。 |
| 12/6/160 KiB/¥5 + 逐份结论 | 可作为**下一批冻结配置**；**不写成长期产品要求**。长期要求应是：自主确定关键研究面、合理覆盖、解释遗漏与停止依据，不能把全面研究缩成固定逐文档流程。 |
| `budget_exhausted`（`3048eca`） | 接受为待验证项，但**用确定性运行验证**状态、持久化与读回即可，不必花钱等模型自然耗尽。 |
| 收尾上限 1200（`84da7b0`） | 提示与校验器已统一（本轮修复）。真实收益未观察到就如实保留，**不专门跑到出现长回复**。 |

## 7. 本轮修的契约不一致

`internal/coreb/contract.go:30` 原先硬编码 `finish.summary at most 800`，而校验器
（`agentruntime.stepSummaryLimit`）已是 1200；`docs-rules-004` 实际送达的 system 消息里
就是这句 800。现在：

- 新增 `agentruntime.ResearchStepLengthGuidance()`，**由校验常量生成整段提示**，
  `contract.go` 改为引用它；
- 新增 `agentruntime.ResearchStepSummaryLimit()` 供测试断言；
- `research_source_prompt_test.go` 不再断言字面量 800，改为与常量比对；
- 新增 `research_step_guidance_test.go`：**逐字段**断言提示里的每个数字都等于校验器强制的值，
  并断言 665/816/828 码点被接受、1201 被拒且诊断带上新上限。

定向验证（无模型调用）结果：提示现为 1200、不再出现 800；816 与 828 这两个历史长度现在通过校验。
`go build ./...`、`go vet`、`agentruntime` / `coreb` / `exportcheck` 三包测试通过。

## 8. 下一步（按用户顺序）

1. ~~处理成果错挂关系与 800/1200 契约不一致~~ —— 契约已修；错挂的**准入机制缺口**已定位（§3.1），
   修复方案待定：准入需要校验"成果所引证据是否真的显示成果所声称的现象"，这属于判定门槛变更。
2. 本表即"当前验收表"。
3. 冻结版本后做一小批**未参与调参**的对象验证：有缺陷 / 合规 / 需要专业分工三类；
   不给漏洞位置、不强制研究路线；重点看覆盖选择、反例处理、成果对应关系、停止理由。
   失败保留，不边跑边改提示刷通过；三次不足以宣称稳定。

原始材料：`work/*/result.json`、`work/*/source-identity.json`、
`work/docs-rules-003/model-findings.json`、`work/docs-rules-004/rounds/round-10.json`。
