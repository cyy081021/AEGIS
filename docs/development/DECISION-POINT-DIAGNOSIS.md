# 两条失败轨迹的决策定位，与一处针对性改动

2026-12-06。受测基线 `5a0c0c3`。本轮**外部模型调用 0**；
定位用 `docs-cover-v2-002` 与 `docs-live-v2-001` 的现成原件。

## 1. `docs-cover-v2-002`：新发现挂到了旧问题上（指引缺口）

逐轮定位：

| 轮 | 动作 | 说明 |
|---|---|---|
| 1–4 | propose → catalog → **check ×2** | 把 4 次调用用在「目录是否完整列出所有文档」上 |
| 5 | session_state | 身份基线 |
| 6–9 | propose → inspect_item → check ×2 | 只查了 1 份文档（review checklist），`exclude` 为 inconclusive |
| **10** | inspect_item | **选中归档文档**——它的 thought 写着「是最有区分力的边界」，选对了 |
| **11** | **record_finding** | **偏差点** |
| 12 | finish | 预算耗尽 |

第 11 轮它的 thought **自己写明**这是另一个问题：

> 当前已确立的问题：q-3b956e5d 的命题在 obs:4 上成立（非成员未收到 internal_note），
> 但该命题是安全性质，成立不构成缺陷。**真正有证据的缺陷是 archived 文档对非 owner 的 guest 可读**

然后它把 Finding 挂到了 `q-3b956e5d`（仍是 open）。服务拒绝 `finding_question_not_supported`。
第 12 轮它理解了错误，但只剩 1 次调用，无法完成"提新问题 → 检查 → 登记"。

**根因不在第 11 轮，在第 1–4 轮**：4 次调用花在「目录完整性」这个与缺陷无关的问题上，
使最有区分力的对象到第 10 轮才被查到。

**指引缺口已核实**：`record_finding` 指引只说「Interpret the original proposition」，
**没有任何一句说"成果必须描述该问题所指的问题"**。

## 2. `docs-live-v2-001`：查了一部分就停（判断问题，不是信息缺口）

| 轮 | 动作 |
|---|---|
| 1–3 | propose → catalog → session_state |
| 4 | inspect_item（归档文档） |
| 5 | check reproduce/**contradicts** |
| 6 | record_finding（成功） |
| **7** | **finish** ← 偏差点，剩 **5 次调用、3 次执行** |

第 7 轮的理由：

> 剩余未覆盖：另外三个文档未逐个读取…预算剩 5 次模型调用、3 次执行，
> **但已无高区分力的新问题**，且核心性质已被反驳，故停止

「已无高区分力的新问题」是**错误前提**：3 份文档未读，其中 `onboarding plan`
是 `note_leaks_to_outsider`（真缺陷）；且 `bob`（reviewer 组成员）从未被观察，
`internal_note` 的组内隔离从未在 reviewer 组文档上检验过。

**必须说清：信息不是缺口。** 逐条核对第 7 轮的 25 条送达消息：

```
YES  "Refutation does not mean remaining coverage is complete"
YES  "On refuted questions, check may record only a declared unperformed_check"
```

**这两条指引已送达，模型仍然停止。** 它的收尾总结也准确列出了 3 份未读文档。
所以这是**判断问题**——与 `ef9fd12`、`13d7c53` 两次教训同类：
**增加措辞不保证被正确理解。**

## 3. 本轮的一处改动（只针对轨迹 1）

`findingGuidance`（`finding-assessment@2`）增加两句：

> The finding must describe the issue the named question is about.
> When the evidence shows an issue that no question covers, propose a question
> for it and check it first; attaching it to an unrelated open question is
> refused as finding_question_not_supported.

理由：
- 这是**契约要求**，不是答案提示——它不告诉模型查哪个对象、也不提委派。
- 直接对应轨迹 1 的偏差点（第 11 轮）。
- 拒绝码 `finding_question_not_supported` 是既有的，模型此前不知道会被这个码拒。

验证：`go vet` 干净；2 个新测试通过；`go test ./...` 全树无失败。

## 4. 本轮**没有**做的事，以及理由

- **没有为轨迹 2 加措辞**。两条相关指引已送达仍被违反；
  在没有证据表明新措辞有效之前，再加一句只是重复 `ef9fd12` 的错误。
- **没有加"未检查对象"到状态里**。轨迹 2 的模型已经从历史里重建出 3 份未读文档
  并写进了收尾——信息到位，判断没到位。加状态字段不改变这一点，
  且属于你明确排除的"新建调度框架"方向。
- **没有扩容量**。轨迹 1 的预算问题源于把 4 次调用花在低价值问题上，不是总额度不足。

## 5. 状态更新

| 项 | 之前 | 现在 |
|---|---|---|
| 成果—证据对应（`9b83e1b`） | 未在真实运行中验证 | **已验证不假拒**：`docs-cover-v2-001` 登记 1 条真阳性成果并通过校验；`002` 的拒绝是 `finding_question_not_supported`（挂错问题），**不是**声称—证据校验误伤 |
| 新发现进入正确问题 | 无指引 | **已加**（本轮） |
| 查得充分 | 3/3 结束运行都留下未读对象 | **未解决**；轨迹 2 是判断问题，本轮改动不覆盖 |

## 6. 采纳的更正

用户指出：「不能说 Worker 没发现漏洞，所以无法观察父 Agent 改判。
阴性结果、证据不足和未覆盖边界，也应当影响后续研究。」

**这条更正成立**，我此前在 `DIVIDED-TARGET-RESULT.md` 与 `CLASS-VARIANT-RESULT.md`
里的框架需要修正：第 4 段（父 Agent 拿到回报后补证或改判）不可观察，
是因为**从未出现"回报与父 Agent 既有判断冲突"的情形**，
而不是因为 Worker 没发现漏洞。`transfer-divided-006` 的 Worker 报回
`exclude/supports`——一个阴性结果——父 Agent 引用了它但没有据此产生新动作；
**"阴性结果是否推动下一步"本身就是一个可观察、且尚未通过的问题。**

原始材料：`work/docs-cover-v2-002/rounds/round-11.json`、`round-12.json`；
`work/docs-live-v2-001/rounds/round-07.json`（含 `effective_messages` 全文）。
