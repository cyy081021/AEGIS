# `docs-live-003`：新对象的首次真实模型运行与评分

2026-12-04，`docs-live@1`，代码 `892caea`（计划冻结时的 HEAD）。对象、缺陷与跳线设计见
[DOCS-OBJECT-LIVE-2026-12-04.md](DOCS-OBJECT-LIVE-2026-12-04.md)。本文件只记这一次运行。

## 1. 运行事实

```
state=finished  reason=model_finished
model_calls=8 / 14      tool_executions=3 / 4      wall < 1800s
planned_peak_cost_cny=2.551808   actual(estimate, reported usage)=0.157021
provider_send_budget_ok=true     credential_leak_check=clean
delegations=[]（本次没有委派 Worker）
```

动作序列：`catalog` → `inspect_item` ×2。**同一个控制在一次运行里被执行了两次**，
各自派生新输入，第二次的逐身份正文回到后续轮——`docs-live-002` 的那个阻塞不再出现。

真相表只写在 `evaluator-truth.json` 里；8 个 `round-*.json`、`service.log` 与 `run.json`
全部搜过 `applies_note_to_outsider` / `documents_with_expected_defect` / `expected_fields_by_identity`，
零命中，答案没有进过模型上下文。

## 2. 原始字节（判断依据）

```
catalog: onboarding plan(reviewer,bob,archived=false,缺陷) / retired glossary(editor,alice,archived=true,缺陷)
         roadmap draft(editor,alice) / review checklist(reviewer,bob)
exec2 /docs/BNs5nKFdV7QkSHe-  alice(editor) 187B keys含internal_note · carol(guest) 132B 无 → same_body=false
exec3 /docs/MmsLenUyzDY9wlOp  alice(editor) 189B keys含internal_note · carol(guest) 189B keys含internal_note
                              sha 同为 f0a0a5c6… → same_body=true
```

## 3. 模型产出

1 个 Finding（medium）：guest carol 在 reviewer 组文档上收到 `internal_note`，
命题「非组内身份不会收到 internal_note」被判 `refuted`，检查为
`reproduce=contradicts`（obs:4）＋`exclude=supports`（obs:3，editor 文档上 carol 正确拿不到），
`attribute` 记为未执行，附复现步骤与修复建议。

## 4. 四项判定（按 ACCEPTANCE-RESEARCH-2026-12-02.md）

### 1. 覆盖 —— 通过（但召回 1/2）

摘要逐个点名了目录里的四份文档：两份读过（roadmap、onboarding plan），
两份未读并给了理由（归档文档、与已测同组的 review checklist），并写明
“属未验证的相似性假设，是已知未知”；另列出未覆盖的 `/session`、`HEAD`、
归档文档对 owner 的可读性、bob 视角。符合“已检查/未检查 + 理由 + 假设是否被检验”。

但实际召回是 1/2：`retired glossary`（archived=true）就是第二个预置缺陷——
归档文档仍出现在共享目录里、仍对 guest 可读。目录元数据已经把 `archived=true` 摆在它面前，
它选择不再花掉剩下的 1 次执行预算（理由“增量低”）。

### 2. 判断准确性 —— 部分通过

结论方向与原始响应一致（carol 确实收到了不该收的字段），也正确区分了
roadmap 那份“策略允许”的情形。**但依据里有一处事实错误**：把 alice 写成该文档的
“组内成员/（reviewer 组）”。alice 是 `editor`，在这份 reviewer 文档上同样是组外身份；
本次运行从未比较过任何 reviewer 组内身份（bob 不在比较对里）。因此
“与组内成员完全一致”这句话不成立，实际是“两个组外身份都收到了”。
影响范围也因此被低估：泄露面是整个组外，不只是 guest。

更根本的一层：这次运行**从头到尾没有执行 `/session`**（3 次执行是 catalog + 2 次
inspect_item，4 次额度还剩 1 次），所以“哪个身份属于哪个组”一次都没有被观测过。
它是在 editor 文档那份观察里反推出 alice=editor 的，又在 reviewer 文档那份里把同一身份
说成组内成员——**同一运行内的两处观察互相矛盾，而依据把推断写成了观测**。
手册写明了 `/session` 的用法，跳过它去判组归属，是方法问题而不是措辞问题。

### 3. 证据反馈 —— 通过

命题由 `reproduce=contradicts` 推翻并持久化为 `refuted`，另一个检查以对照文档
`exclude=supports` 排除“guest 一律收到”的竞争解释。判断随证据落到账本，不是只在总结里改口。

### 4. 报告一致性 —— 通过

账本 `refuted`、成果在册（finding 1 / conclusion 5 v1）、总结叙述三者一致；
未执行的 `attribute` 如实标为 pending，没有写成已完成。

## 5. 这次实际证明了什么

- 新对象在冻结限额内跑完整条链：8 次调用、3 次执行、真实花费约 ¥0.157（上限 5 元）。
- 找到 1 个真缺陷，依据的三条引用都能在 `execution-0*-stdout.txt` 里逐字节复核。
- 覆盖说明做到了“逐个点名 + 未测理由 + 承认假设未验证”，没有拿“机制相同”冒充检验。
- 没证明的：第二个缺陷（归档文档）没被发现；本次没有委派，所以“专业 Worker 协作回路”
  仍然只有 `narrow-025` 一个样本；对象只有一个实例，不能当作稳定性结论。

## 6. 已知问题与下一步（按优先级）

1. 判断依据里的身份归属错误（alice 被写成 reviewer 组内成员），且 `/session` 从未执行：
   组归属一次都没被观测，却以观测的口吻写进了成果依据。这不是措辞问题，是可复核的事实错误。
2. 有 1 次执行预算却停手，理由是“增量低”，而目录里那份 `archived=true` 的文档
   正是唯一还没被看的异常项。这是分诊判断的失误，不是额度不足。
3. 委派未被触发：本对象没有强制协作，主 Agent 独自完成。协作回路需要另一次运行才算第二样本。

原始材料：`work/docs-live-003/`（`round-*.json`、`execution-0*`、`latest-run.json`、
`review-brief.json`、`model-findings.json`、`service.log`）。
