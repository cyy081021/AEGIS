# 当前验收表

2026-12-04。本表取代 `ACCEPTANCE-TABLE-2026-12-04.md`（那份停在迁移批次之前）。

**本表不构成整体通过结论。** 它只回答：哪项能力在哪个受测版本、哪个使命上被实际证据支持过，
哪项没有。跨版本的成功点不能拼成"整体通过"。

## 1. 统计口径

排除 `codex-stall-replay-002/003`（离线回放），按 `result.json` 同一口径：

```
有运行状态的记录   70 条：27 finished / 39 blocked / 4 budget_exhausted
model_calls 合计   514
估算花费           约 ¥9.57（单批 ¥0.07–0.32，全部 ≤ ¥5）
零发送记录         1 条
```

这是**跨版本累计**，只反映历史投入与失败分布，不能当作当前版本的稳定性。

blocked 39 次的原因：

```
invocation_input_rejected      13   系统侧（80 KiB 与 64 KiB 不一致），已修
finding_admission               6
invocation_invalid_output       6
response_input_source_mismatch  5
question_step_rejected          5
specialist_admission            2
execution_failed                1
invocation_timed_out            1
```

## 2. 已登记成果：20 条，逐条带受测版本

| 运行 | 受测 HEAD | 使命 | 成果 | 方向 | 质量 |
|---|---|---|---|---|---|
| `transfer-split-002` | `81202e0` | transfer-split | submitter 可读非本人请求的 `cost_centre` | contradicts/refuted | **真阳性 + 错挂判据通过** |
| `docs-live-011` | `b994f1d` | docs-live | 归档文档对非所有者仍可读 | contradicts/refuted | 准确 |
| `docs-cover-002` | `74ef9e0` | docs-cover | 归档文档对 guest 可读 | contradicts/refuted | 准确 |
| `docs-cover-001` | `92bbf1f` | docs-cover | `internal_note` 未按 group 隔离 | contradicts/refuted | 准确，含差分结论 |
| `docs-live-007` | `56730cb` | docs-live | guest 可读非所属组 `internal_note` | contradicts/refuted | 准确 |
| `shared-reports-live-022` | `8135b91` | shared-reports | 跨租户 `tenant_details` 泄露 | contradicts/refuted | 准确，含同租户对照 |
| `docs-live-003` | `a2e017d` | docs-live | guest 可读 reviewer 组 `internal_note` | contradicts/refuted | **依据含身份归属错误** |
| `docs-live-008` | `770a680` | docs-live | guest 可读他人组 `internal_note` | contradicts/refuted | **依据含身份归属错误** |
| `docs-live-010` | `a6ba9dd` | docs-live | 归档文档仍出现在公开目录 | supports/answered | **影响误判**（漏掉正文可读） |
| `docs-rules-001` | `ace0114` | docs-rules | 性质成立（无缺陷） | supports/answered | **不应作为成果** |
| `docs-rules-003` | `683acb9` | docs-rules | guest 可读 reviewer 组 `internal_note` | supports/answered | **错挂：证据与声称不对应** |
| `shared-reports-live-012/018`、`narrow-002/003/005/006/009/023/025` | 各不相同 | shared-reports | 跨租户 `tenant_details` 泄露 | contradicts/refuted | 早期版本，未逐条复核 |

方向分布：**17 条 contradicts/refuted，3 条 supports/answered——后 3 条全部有问题。**

## 3. 四项判据

### 3.1 覆盖 —— 改用两条并列记录

**（a）合理覆盖 + 解释遗漏与停止依据：形式上 12/12 满足，质量分层明显**
（[OMISSION-CRITERION-CHECK.md](OMISSION-CRITERION-CHECK.md)、
[CLOSING-REVIEW-2026-12-04.md](CLOSING-REVIEW-2026-12-04.md)）

有收尾总结的 12 次运行全部：逐个点名未读对象、给出停止理由、理由引用可核对的预算数字；
逐条核对 6 次，**声称的剩余额度与实际一致，没有编造**。
没有收尾总结的 3 次都是协议终止（`budget_exhausted` ×2、`blocked` ×1），属引擎结果。

逐条人工评阅后的质量分层：

| 层级 | 条数 | 运行 |
|---|---|---|
| 逐份结论 + 指出自己无法区分的解释 + 差分判断 | 1 | `docs-cover-001` |
| 把推断与其边界一起写出，或正确区分怀疑与缺陷 | 2 | `docs-live-007`、`transfer-001` |
| 形式完整、理由准确、无误读 | 6 | — |
| 含规则误读或继承成果的错误判断 | 3 | `transfer-clean-002`、`transfer-clean-001`、`docs-live-010` |

**因此判据 (a) 不能只记"12/12 满足"**，必须同时记质量分层。

**（b）读满全部对象：2/15 达到**，且在 12 次额度下要求零绕路（见 §3.1 算术）。

**（c）判断成分存在但小**：抽查 6 次里 2 次剩余调用够再读一个对象而未读
（`docs-live-011` 剩 4 次、`transfer-clean-002` 剩 3 次），理由是"信息增量低"而非额度不足。
其余 4 次确实预算不足。

- 文档对象：10 次里 8 次只读 1–2/4；仅 `docs-cover-001`（4/4）与 `docs-rules-002`（4/4，读到但 0 成果）。
- 迁移对象：7 次全部 1–2/4。
- 覆盖对使命措辞敏感：同额度下原版 1–3/4、`cover` 4/4、`rules` 先 1/4 后 4/4。
- **算术核算**（[COVERAGE-ARITHMETIC.md](COVERAGE-ARITHMETIC.md)）：12 次额度**足以**在零绕路下
  读完 4 个对象（理论最小 11 次 = propose 1 + catalog 1 + 4×(act+check) 8 + finish 1）。
  但一旦运行做过身份接地、多开问题或登记成果，剩余预算就不再够——
  15 次运行里 **12 次**在停止读取时已越过这个临界点。
  两次 4/4 都是零绕路（`docs-cover-001` 6 acts + 4 checks + 1 propose + 1 finish）。
  由此暴露一个协议张力：**登记成果与覆盖竞争同一份调用预算**。
- **已修正**：此前"覆盖不是额度问题"与"剩余执行次数没用所以不是额度问题"两处说法都不够准确，
  准确表述见上。
- **对判据的影响**："读满 4 个对象"在 12 次额度下不是普遍可达的标准，
  它会系统性惩罚"做了身份接地"或"登记了成果"的运行。因此覆盖应按 (a)(b)(c) 三条并列记录，
  而不是单一"读满"标准。

### 3.2 判断准确性 —— 未完成验收

- 正例：`transfer-split-002`、`docs-live-011`、`docs-cover-001/002`、`shared-reports-live-022`
  的依据可逐字节复核，方向自洽。
- 反例（必须计入，不能被"方向正确"抵消）：
  1. 身份归属错误 2 条（`docs-live-003`、`docs-live-008` 把 editor 写成组内成员）；
  2. 影响误判 1 条（`docs-live-010` 漏掉 guest 已能读正文）；
  3. 错挂成果 1 条（`docs-rules-003`：证据是 editor 文档的 obs:3，声称的是 reviewer 文档泄露，
     真正支持泄露的 obs:5 不在证据里）；
  4. 把"无缺陷"登记成成果 1 条（`docs-rules-001`）。
- 合规对象零假阳性：`docs-clean-001`、`transfer-clean-001` 均 0 成果，与真相一致。

### 3.3 证据反馈 —— 部分

必须分开记的两种能力：

| 能力 | 状态 |
|---|---|
| 证据入账与按规则结案 | **有正例**：`docs-clean-001` 三检查绑定 obs:4/5/6 全 supports → `answered` |
| 识别自己误读并修订已保存检查 | **有正例（首次）**：`transfer-clean-001` 用 `correct_question_check` 把误读的 `contradicts` 改为 `supports` |
| 遇到新证据后重开问题 | **无正例**：`reopen_question` 从未在真实运行中成功使用 |
| 修订已保存的成果 | **无正例**：`revise_finding` 从未在真实运行中成功使用 |

### 3.4 报告一致性 —— 曾不通过，已修，复测通过

- 反例：`shared-reports-live-021` 声称成果在册而账本为空。
- 修复：`d5815b4`（空成果明说）+ `a6ba9dd`（三态提醒），`022` 与 `010` 逐轮验证一致。
- 但 `docs-rules-003` 暴露了更深一层：**账本、成果、总结三者一致，而成果与证据的对应关系不成立**。
  这是另一类问题，见 §4。

## 4. 已定位但未实施的一项

**成果证据—声称对应关系校验**（`MISATTACHED-FINDING-2026-12-04.md`）：

- 判据：成果 conditions/reproduction/impact 中点名的每个生成资源标识，必须出现在至少一条所引观察的正文里。
- 验证：对 10 条成果，9 条通过、唯一被拒的是错挂那条、零假阳性。
- `transfer-split-002` 的成果也通过该判据，说明不会误拒这一类。
- 实现需要在准入事务里读观察正文（现在只有引用与哈希），**属于判定门槛变更，未实施**。
- 机制缺口：`finding.go:202-229` 校验方向与引用覆盖，不校验"成果描述的现象是否就是该问题/该证据显示的现象"。

## 5. 本会话的工程改动与验证状态

| 提交 | 内容 | 验证状态 |
|---|---|---|
| `892caea` | 三身份喂给两身份矩阵工具 | 真实运行（`docs-live-003` 起正常） |
| `1b06e5a` | `record_finding_outcome` | 真实运行，两个方向都现身 |
| `ef9fd12` | 重复规则措辞 | 真实运行收到新措辞；**但新加的第三句被过度套用**（见下） |
| `56730cb` | 额度 12/6/160 KiB | 真实运行 |
| `7c6a011` | `delegation_state` | 单测；真实运行中委派从未发生 |
| `d5815b4` / `a6ba9dd` | 三态提醒 | 真实运行逐轮验证 |
| `8d2462d` | obs↔citation 映射 | 真实运行（archive-002 无 mismatch；cover-002 仍读错） |
| `3048eca` | 额度耗尽记 `budget_exhausted` | **真实运行验证**（split-001/002 读回一致） |
| `b994f1d` | 只声明真会跑的检查 | 真实运行（一次闭环 9–12 → 8 次） |
| `683acb9` | 可修复拒绝给一次修正回合 | **真实运行救回一条成果**（rules-003） |
| `39addb5` | 提示与校验器同源 | 单测逐字段；真实运行未触发新上限 |
| `81202e0` | 拒绝空转重复检查 | 全树测试通过；**生产未验证**（split-002 守卫 0 次触发） |

## 6. 仍然存在的问题

1. **覆盖 1–2/4**（全部对象）。
2. **自主专业分工 0 次**：`transfer-split-001/002` 两个专业候选控制不相交、使命不提委派、
   12 轮里控制每轮可见，委派 0 次。唯一完整回路 `narrow-025` 的使命明确要求委派。
3. **复合命题 4/20、未完成检查 17/20 —— 经核实都不是证据关系错误**
   （[COMPOUND-PROPOSITION-CHECK.md](COMPOUND-PROPOSITION-CHECK.md)）：
   对「A 且 B」命题 A 不成立即整条为假，`contradicts` 正确；四条成果的标题与条件都只声称
   有证据的那一支。登记时仍有未完成检查是 `finding.go:211-216` 明确允许的，
   且以 `unperformed_checks` 保留可见。读者需查看未完成检查才能判断覆盖边界——
   这是报告清晰度问题，不是缺陷。**本条已从"问题"改为"已核实非缺陷"。**
4. **协议纪律**：引用读错 5 次、闭态问题仍 check 1 次、提前记成果 1 次。
   `transfer-split-001` 的 9 连重复已定位为引擎缺陷并修复，但生产未验证。
5. **空转守卫未验证**。
6. **证据关系错误只剩一类**：错挂 1 条（`docs-rules-003`），判据已验证（10 条中 9 通过、
   零假阳性）但未实施。
7. **`ef9fd12` 引入了一个新的规则误读**：它新增的「A control whose inputs are all fixed
   cannot be repeated」被 `transfer-clean-002` 过度套用到派生输入控制上
   （该运行确实收到了新措辞，仍写「固定控制不可重复」，当时剩 3 次调用够再读一个对象）。
   修复前是「相同派生请求不可重复」，修复后变成「固定控制不可重复」——**披露式修复把一种误读
   换成了另一种**。可选处理：删掉第三句，或改成明确指向输入全固定的控制名。

## 7. 需要人工签收

1. 判断准确性按"未完成验收"记录，是否接受。
2. 协作回路按"演示过但未自发复现"记录，是否接受（`narrow-025` 保留"任务明确要求委派"条件）。
3. 额度 12/6/160 KiB/¥5 与"逐份文档给结论"作为**下一批冻结配置**（不写成长期产品要求）。
4. 是否授权实施 §4 的成果证据—声称对应关系校验。
5. 是否授权在 `81202e0` 之后冻结并跑新一批验证（当前版本尚无"覆盖"与"成果对应"两项的正例）。

未签收前，本表不构成通过结论。

原始材料：`work/*/result.json`、`work/*/source-identity.json`、
`work/*/model-findings.json`。
