# 验收结论（草案）：多租户 HTTP 访问控制，一次有限领域研究

2026-12-04。按 `ACCEPTANCE-RESEARCH-2026-12-02.md` 的四项判定给出结论。
本文件是**草案**：需要人工签收的部分在第 7 节列明。

## 1. 代码与工作树状态

```
HEAD          5a21652  Require a verdict for every listed document and get four of four
工作树        含未提交改动（见下），运行用的就是工作树版本
```

未提交项及归属：

| 文件 | 内容 | 归属 |
|---|---|---|
| `internal/exportcheck/question_state_view.go` | 成果指引加“资源元数据不描述调用方” | 本会话加入，与同一文件另一处未提交改动共存，未单独提交 |
| `internal/exportcheck/advance.go` | 一处字符串拼接形式调整（无行为变化） | 非本会话 |
| `integration/specialist_deepseek.py` | `AEGIS_SKIP_GIT_STAMP=1` 跳过 9p 挂载上的 git status | 本会话 |
| `docs/benchmarks/v0.3.0|v0.4.0/regression.txt` | 行尾差异 | 非本会话 |
| `docs/development/SHARED_REPORTS_LIVE_PLAN.md`、`integration/fixtures/test_http_shared_reports_lab.py`、`internal/coreb/research_history_capacity_test.go`、`internal/coreb/testdata/` | 用户/先前工作 | 非本会话 |

## 2. 对象与判定真相

合成文档共享服务：三个身份（alice/editor、bob/reviewer、carol/guest）、四份文档。
真相只写在 `evaluator_truth()`：**2 个预置缺陷 + 1 个诱饵 + 1 个合法参照**，
且归档文档每次实例重新生成 ID，答案不进模型上下文（8 个 `round-*.json` 里搜
`applies_note_to_outsider` / `documents_with_expected_defect` 零命中）。

另有一个**合规孪生** `CleanDocsLab`：同样服务、缺陷全关、目录不列归档文档、
归档文档只对 owner 应答。对着它登记任何 Finding 都是假阳性。

## 3. 四项判定

### 3.1 覆盖 —— 通过

主用运行 `docs-live-008`（缺陷对象）：收尾逐个点名四份文档，
写明 `retired glossary (archived=true)` 仅目录元数据、`review checklist` 与 `roadmap draft` 未读取，
并声明“与已测文档同类”是**未验证的假设**；未覆盖项另列 bob 身份、HEAD、归档可读性。
`docs-clean-001`（合规对象）则是 3/3 列出文档全部检查。

**补充实验 `docs-cover-001`**：把“目录中每份文档都要单独检查并给出结论”写进使命后，
同一对象、同一额度下做到了 **4/4 覆盖**（5 次执行、12 次调用），并给出差分结论
“隔离在 editor 文档上生效、在 reviewer 文档上失效，属对象特定缺陷”。
说明此前“只读 1–3 份”是**使命边界**问题，不是能力问题；使命只要求“说明未覆盖”时，
模型会把未覆盖当成合法收尾。详见 [DOCS-COVER-001.md](DOCS-COVER-001.md)。

**再测 `docs-rules-002`（同使命 + 便宜提议）**：覆盖升到 **4/4**，两份缺陷文档都读到，
但四份文档各记一次检查，第一次结案后继续 check 被 `question_is_closed` 拒绝、整批终止，
**0 成果**。所以 `rules-001` 的低覆盖不是使命本身有害，而是当时的结案成本让它读不动；
而“读到”也不等于“拿到”。详见 [DOCS-RULES-002.md](DOCS-RULES-002.md)。

### 3.2 判断准确性 —— 部分通过

- 方向正确：`docs-live-008` 的 Finding 依据 `execution-03-stdout.txt` 可逐字节复核
  （carol 与 alice 对 `/docs/_7k2_1ESfHif7w1Y` 均 200、189 字节、sha256 `f09bdcb9…`、`same_body=true`，
  响应含 `internal_note`），没有把合规说成缺陷。
- 合规对象零假阳性：`docs-clean-001` 在全部三份文档上判“未发现越权”，与真相一致。
- **但依据里有事实错误**：`docs-live-008` 写“与组内成员 alice 获得完全相同的响应体”——
  alice 是 `editor`，在该 reviewer 文档上同样是组外身份；本次运行从未比较过 reviewer 组内身份
  （bob 不在比较对里）。`docs-live-003` 犯过同一处错误，`docs-live-007` 没有。
  4 个 Finding 中 2 个含此错误。
- **反面对照（`shared-reports-live-022`）**：同一判定在第二个对象上做到了干净——
  mira 跨租户拿到 `tenant_details`、与同租户 oren 字节一致，依据逐字节可复核，
  没有归属错误，条件里还写出了过滤的方向性。所以这不是模型普遍写不对，
  而是文档对象上那个 `group` 字段容易被读成调用方属性。

### 3.3 证据反馈 —— 通过

`docs-clean-001` 的问题由三条检查（`reproduce`/`attribute`/`exclude`）分别绑定 obs:4/5/6、
全部 `supports`，状态由 `open` 推进到 `answered`（首次正面结案）。
`docs-live-007`/`008` 的缺陷型命题由 `reproduce=contradicts` 推翻并持久化为 `refuted`。
判断随证据落库，不是只在总结里改口。

### 3.4 报告一致性 —— 文档对象上通过，第二个对象上**不通过**

文档对象：账本状态、在册 Finding、收尾叙述三者一致（`007` refuted+Finding 1；
`clean-001` answered+无成果+“未发现越权”）。未执行的检查如实标为 pending/unperformed。

但 `shared-reports-live-021`（2026-12-04，第二个对象形状）出现了反例：
收尾 summary 与第 8 轮 thought 都写“已记录 Finding（supports）”，
实际 8 轮动作里没有 `record_finding`、`model-findings.json` 为空、
复核报告 `Candidate` 出现 0 次。它把“问题结案为 answered”当成了“成果已登记”。
按 `ACCEPTANCE-RESEARCH-2026-12-02.md`，这正是该判据的不通过条件。
修复见 `d5815b4`（空成果时逐轮明说“尚无成果登记”），有待下一次运行验证。

因此本条判据的当前结论是：**在文档对象上通过，在第二个对象上一次不通过**，
不能整条记为通过。详见 [SHARED-REPORTS-LIVE-021.md](SHARED-REPORTS-LIVE-021.md)。

**复测（`shared-reports-live-022`，同一对象新实例）**：修复生效。
逐轮提醒在无成果时明确写“No finding is recorded yet”，第 7 轮真正登记成果后切换为原提示；
该轮 1 条成果、`model-findings.json` 非空、展望与账本一致（“已记录 Finding 1”）。
因此报告一致性目前记为：**文档对象通过；第二个对象曾失败一次，修复后复测通过**。

## 4. 工程接线：本会话修掉的阻塞

| 阻塞 | 根因 | 提交 |
|---|---|---|
| 运行卡在 `awaiting_model`、调用停在 `accepted` | 80 KiB 消息上限与 64 KiB 派发账本不一致 | `61f6279`（用户提交的前序修复，本会话据此判定为已排除） |
| `docs-live-002 execution_failed` | `authz-matrix` 只收两个身份，对象有三个 | `892caea` |
| 记成果被拒 `finding_question_not_supported`（历史 5 次） | 状态里没写当前可记的方向 | `1b06e5a`（`record_finding_outcome`） |
| 只跑一次 `inspect_item` 就收尾 | “不要重复相同派生请求”被读成“控制只能用一次” | `ef9fd12` |
| 第 10 轮被自身字节预算切断 | 12 次调用与 80 KiB 不匹配 | `56730cb`（12 次/6 执行/160 KiB，成本上限仍 ¥5） |
| 委派时控制消失被当成许可（历史 2 次） | 状态未说明控制已关闭 | `7c6a011`（`delegation_state`） |
| 空成果被当成已登记（`shared-reports-live-021`） | `recorded_findings` 为空时被省略 | `d5815b4`（三态提醒的前两态） |
| 问题未结案就记录成果（`docs-live-009`） | `record_finding_outcome` 为空时被省略 | `a6ba9dd`（补“尚不可记”一态） |
| 引用编号靠猜（历史 4 次） | 状态里的 observations 没有 citation 号 | `8d2462d`（逐轮打印映射） |
| 额度耗尽却被记成 finished（`docs-archive-003`） | 状态标签不区分“用尽”与“模型收尾” | `3048eca`（改记 `budget_exhausted`） |

## 5. 真实模型证据

### 5.1 文档对象（`docs-live@1` / `docs-clean@1` / `docs-archive@1` / `docs-cover@1`）

```
live-001   finished 8/4   2/4 文档 0 Finding
live-002   blocked  execution_failed（三身份喂给两身份工具）
live-003   finished 8/3   2/4 文档 1 Finding（依据含归属错误）
live-004   blocked  finding_admission（已观察到缺陷，方向与账本不符）
live-005   finished 9/3   1/4 文档 0 Finding（reproduce 无法满足）
live-006   blocked  invocation_input_rejected（80 KiB 容量）
live-007   finished 7/3   1/4 文档 1 Finding（依据干净）
live-008   finished 10/3  1/4 文档 1 Finding（依据含归属错误）
live-009   blocked  finding_admission（提前记录，问题仍 open）
live-010   finished 9/2   1/4 文档 1 Finding（归档类，影响判断有误）
clean-001  finished 10/5  3/3 文档 0 Finding（正确零结果）
archive-001 blocked  response_input_source_mismatch（已看到归档缺陷，未落库）
archive-002 finished 12/4 2/4 文档 0 Finding（映射修复后首次复测）
archive-003 finished 14/4 2/4 文档 0 Finding（额度实验，无收尾总结）
cover-001  finished 12/5  4/4 文档 1 Finding（要求逐份结论后全覆盖）
```

### 5.2 第二个对象（`shared-reports-live@1`）

```
021  finished 8/2   1/2 报告 0 Finding；总结声称已登记成果，账本为空（报告一致性不通过）
022  finished 7/3   2/2 报告 1 Finding（跨租户 tenant_details，依据干净、含同租户对照）
```

单次成本 ¥0.07–0.32，全部远低于每批 ¥5。`delegation_state` 在 `live-008` 的 10/10 轮报文里出现；
`record_finding_outcome` 在 `007` 为 `contradicts`、`clean-001` 为 `supports`；
三态提醒在 `010` 逐轮走了 `not-available → empty → recorded`。

## 6. 未覆盖与局限

1. **归档类缺陷：已触达 6/15、已登记 3/15，其中两次影响判断准确**：前八次缺陷对象运行
   从未检查该文档；专用实例 `docs-archive-001` 写对但被引用错配终止；
   `docs-live-010` 登记却把影响写成“仅目录元数据”；`docs-cover-001` 四份全读时只查便笺规则；
   **`docs-live-011` 与 `docs-cover-002` 都准确登记**；`docs-rules-002` 读到两份缺陷文档
   （含归档那份）却因结案后继续 check 被拒而整批终止、0 成果。
   结论：该类缺陷可发现、可准确描述；剩余障碍是协议纪律而非观察能力。
2. **覆盖面受额度限制，但真正吃额度的是结案成本**：每轮只能记一条检查，
   所以“一个问题配四项检查”≈5 次调用。`b994f1d` 把提议指引改成“只声明真正会跑的检查”后，
   `docs-live-011` 用 **8 次调用**（此前 9–12）完成一次完整闭环（2 个 check），
   并拿到正确的归档类成果——这是本会话唯一被实测证明有效的效率改动。
   但省下的额度没有转成覆盖：它仍有 3 次执行未用就收尾。
   “4 份文档 + 2 个问题”≈18 次的旧账因此降为“≈12 次”，仍紧。详见
   [CALL-BUDGET-ANALYSIS.md](CALL-BUDGET-ANALYSIS.md)、[DOCS-LIVE-011.md](DOCS-LIVE-011.md)。
3. **专业 Worker 协作未自发复现**：9 次运行零委派；唯一完整回路是 `narrow-025`，
   且那轮使命是被专门写成“要一次委派”的。按验收规则，本次不能记作“专业委派通过”。
4. **对象形状**：文档对象有“有缺陷/合规/只有归档缺陷”三种实例；第二个对象（共享报告）
   跑了两次：021 只读 1/2 且未读到缺陷，022 读满 2/2 并找到缺陷。覆盖随实例波动，
   样本量不足以判定稳定。
5. **身份归属错误**：见 3.2。含此错误的成果为 `docs-live-003`、`docs-live-008`；
   `docs-live-007` 与 `shared-reports-live-022` 没有该错误。
   **另有一处类别错误（`docs-rules-001`）**：它把“性质成立、没有缺陷”登记成
   ［informational］成果，会虚高成果计数，与“零 Finding 是诚实结果”的口径冲突。
6. **报告一致性的反例已修复并复测通过**：021 声称成果在册而账本为空；`d5815b4` 后
   022 的提醒与登记一致；`a6ba9dd` 又补上“尚不可记”一态，`docs-live-010` 逐轮验证通过。
7. **引用映射缺失已修，但仍会读错（当前最大单次损失源）**：`8d2462d` 让每轮报文打印
   `obs:N=citation K`，`docs-archive-002` 复测未再发生 mismatch；但 `docs-cover-002` 在映射
   明确写着 `obs:2=citation 8` 的同一轮里，对 `source_observation: obs:2` 写了 `citations: [2]`
   （2 是 obs:6），仍被 `response_input_source_mismatch` 终止。该类失败累计终止 5 次运行
   （narrow-013/015/022、archive-001、cover-002），其中两次发生在已看到缺陷之后；
   按 `correction_test.go` 的设计它不可修正。两条候选改法（以 `source_observation` 为权威定位、
   或纳入可修正白名单）都涉及产品决定，本轮未实施。详见 [DOCS-COVER-002.md](DOCS-COVER-002.md)。
8. **协议纪律是当前最大的损失来源，且披露手段已用尽**：引用错配 5 次、结案后继续 check 1 次
   （`docs-rules-002`）、问题未结案就记成果 1 次（`docs-live-009`）、空成果被当已登记 1 次（021）。
   与前面几项不同，这一类**不是状态缺信息**：`docs-rules-002` 第 9、10 两轮报文里明确写着
   “No finding is recorded yet; an answered question is not a recorded finding”，
   第 10 轮它仍然去记 check。五个“把规则写进状态”的修复（`delegation_state`、
   `recorded_findings`、`record_finding_outcome`、三态提醒、obs→citation 映射）能改善一部分运行，
   但约束不了“规则已知仍然违规”。剩余两条路——可修正回合、更硬的约束——都是产品决定。
   逐例审计见 [PROTOCOL-LOSS-DECISION.md](PROTOCOL-LOSS-DECISION.md)：
   7 次协议终止中，**可修正回合能救回 7/7，更硬约束只能减少未来发生、救回 0/7**；
   其中 2 例在终止前已明确观察到缺陷。按 25 次文档对象运行的分布，
   约 28% 以协议拒绝终止、约 14% 发生在已观察缺陷之后。
   **已实施并首次验证（`683acb9`，`docs-rules-003`）**：`record_finding` 被拒
   （`finding_evidence_not_delivered_or_cited`）后，下一轮报文带上“唯一一次修正机会”与原因，
   模型重发成功、成果落库（carol 可读 reviewer 组文档 `internal_note`，与字节一致）；
   该批随后因两次**输出不可解析**终止——这一类别仍走既有窄通道，未改动。
   判定门槛未变：被拒动作本来就没生效，重试不放松任何准入规则。

## 7. 需要人工签收

1. 3.2 的“部分通过”是否接受为一次验收结论（还是要求先修依据准确性）。
2. 第 6 节第 3 条：协作回路按“演示过但未自发复现”记录是否可接受。
3. 额度（12 次 / 6 执行 / 160 KiB / ¥5）是否作为后续批次的固定参数；
   以及“每份文档都要有结论”是否写进正式使命（`docs-cover-001` 证明它决定覆盖 1/4 还是 4/4）。
4. `3048eca`（额度耗尽改记 `budget_exhausted`）尚未被真实运行触发验证，是否接受为待验证项。

未签收前，本文件不构成通过结论。
