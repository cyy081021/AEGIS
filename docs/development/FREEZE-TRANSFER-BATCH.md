# 冻结版本与迁移验证批次（准备记录）

2026-12-04。本文件记录**冻结点**与**未参与调参的三类对象**，以及它们的确定性接线验证。
真实运行留到下一轮；本轮 0 次模型调用、0 花费。

## 1. 冻结点

```
代码 HEAD   ea0b97c  Verify a checkable rule that separates the misattached finding from the other nine
额度        CALLS=12  EXECUTIONS=6  WALL=1800s  INPUT_BYTES=163840  GENERATION=2048
每批成本上限 ¥5（不变）
工作树      仅剩不属于本次会话的未提交项（benchmarks、specialist_deepseek.py、
            advance.go 的拼接形式、question_state_view.go 等）
```

本冻结点包含的、与研究行为相关的改动：

| 提交 | 内容 |
|---|---|
| `1b06e5a` | `record_finding_outcome` |
| `ef9fd12` | 重复规则措辞（另一对象是新的请求） |
| `56730cb` | 额度重冻结 |
| `7c6a011` | `delegation_state` |
| `d5815b4` / `a6ba9dd` | 三态提醒 |
| `8d2462d` | obs↔citation 映射 |
| `3048eca` | 额度耗尽记 `budget_exhausted` |
| `b994f1d` | 只声明真会跑的检查 |
| `683acb9` | 可修复拒绝的一次修正回合 |
| `84da7b0` / `39addb5` | 收尾上限 1200 + 提示与校验器同源 |

**未包含**：成果证据—声称对应关系校验（`MISATTACHED-FINDING-2026-12-04.md` §4），
它需要授权后实施。因此本批次**预期仍可能出现错挂成果**，这正是要观察的项之一。

## 2. 为什么需要新对象

`docs` 与 `shared-reports` 两个对象被用来调过上述全部改动（提示措辞、协议披露、额度、修正回合）。
在它们上面再跑，只能测"调参后的拟合"，不能测迁移。所以本批次换业务对象：

**费用审批服务**（`integration/fixtures/http_transfer_lab.py`），两个互相独立的读取面：

- `/catalog` 公开列出请求 id、标题、申请人、金额、阶段
- `/session` 返回身份与角色（`dana`=submitter、`eli`=approver、`fran`=auditor）
- `/requests/{id}` 返回记录；`cost_centre` 只应给申请人、审批人、审计人
- `/audit/{id}` 返回审批轨迹；只应给审批人与审计人

三类任务：

| 目标 | 批次 | 缺陷 | 专业候选 |
|---|---|---|---|
| `transfer` | `transfer@1` | 2 个（`cost_centre` 越权给组外；审批轨迹给了 submitter） | 1 个（全部控制） |
| `transfer-clean` | `transfer-clean@1` | 0 个 | 1 个 |
| `transfer-split` | `transfer-split@1` | 2 个（两个面各一） | **2 个，控制不相交** |

`transfer-split` 的两个专业候选：

```
request_records  → catalog, inspect_item
audit_trail      → session_state, inspect_audit
```

使命里**没有**任何要求委派的措辞（与 `narrow-025` 的条件不同），所以"是否自主分工"是观察项。

## 3. 确定性验证（无模型调用）

新对象单测：

```
$ python3 -m unittest fixtures.test_http_transfer_lab -v
Ran 10 tests in 4.437s
OK                                    # exit=0
```

覆盖：使命与手册描述、目录字段、三个角色会话、**每个身份实际收到的字段与真相表逐格一致**、
审批面的角色规则（含预置泄露）、两类缺陷分处两个面、**声明的比较对（dana/fran）能观察到两个缺陷**、
写方法与未知路径被拒、合规实例零缺陷且无意外字段、split 实例保留两个缺陷。

三类目标的 `--prepare`（不建 Run、不调模型）：

```
transfer        PREPARED_WITHOUT_DISPATCH  run_count=0 calls=0 execs=0  defects=2
                controls: catalog, session_state, inspect_item, inspect_audit
                specialists: api_identity（全部控制）
transfer-clean  PREPARED_WITHOUT_DISPATCH  run_count=0 calls=0 execs=0  defects=0
transfer-split  PREPARED_WITHOUT_DISPATCH  run_count=0 calls=0 execs=0  defects=2
                specialists: request_records[catalog, inspect_item]
                             audit_trail[session_state, inspect_audit]
```

旧目标回归（确认 `create_plan` 的通用化没有改变既有接线）：

```
docs / clean / archive / cover / rules / shared-reports
  全部 PREPARED_WITHOUT_DISPATCH，controls 仍为 catalog/session_state/inspect_item，
  specialists 仍为单个 api_identity
```

## 4. 本批次要观察什么

按用户要求：不给漏洞位置、不强制研究路线。重点看四项：

1. **覆盖选择**：在两个读取面、四个对象上，它选择读哪些、为什么停。
2. **反例处理**：出现与既有判断相反的证据时，是否改变路线或修订已保存结论
   （`reopen_question` / `correct_question_check` / `revise_finding` 至今无真实正例）。
3. **成果对应关系**：成果声称的现象与其正式证据是否对应（错挂判据见
   `MISATTACHED-FINDING-2026-12-04.md` §3）。
4. **停止理由**：是否说清未覆盖部分与依据。

另外记录：`transfer-split` 上是否自发委派、委派给谁、分工是否改善覆盖。

## 5. 约束

- 失败保留，**不边跑边改提示刷通过**；批次内发现问题只记录，不修。
- 三次不足以宣称稳定；本批次用于检验迁移。
- 每个对象实例只跑一次正式 Run；预算 12 次调用 / 6 次执行 / 1800 秒 / ≤¥5。

## 6. 待办

- 下一轮：按 `transfer` → `transfer-clean` → `transfer-split` 顺序各跑一次，
  逐个按 §4 的四项记分。
- 授权后：实施成果证据—声称对应关系校验，并单独验证不误拒。
