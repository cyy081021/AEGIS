# 可修正回合：实现、首次救人、以及它救不了的那一类

2026-12-04，提交 `683acb9` 实现"分类拒绝 → 一次带原因的修正回合"，
`docs-rules-003` 是第一次真实验证。

## 1. 实现要点

- 只有**动作可原地修复**的边界进入重试白名单：`question_step_rejected`、`finding_admission`、
  `specialist_admission`、`research_revision_admission`、`response_input_*`（含 citation mismatch）。
- 基础设施类边界（`execution_admission`、`work_unit_admission`、`objective_source`、
  `observation_context_rejected`）**不重试**——重试只会得到同样的拒绝。
- 每次运行只有一次：`RefusalUsed` 落在 checkpoint 里，重启也换不来第二次。
- 拒绝时把 `边界: 原因码` 写进下一轮报文，并明确“这是你唯一一次修正机会”。
- **判定门槛一个字没动**：被拒的动作本来就没生效，重试不放松任何准入规则。

## 2. 首次真实验证：救回了一条成果

```
finished 前 blocked / invocation_invalid_output   12 次调用   4 次执行   ¥0.285
覆盖 3/4（roadmap、retired glossary、onboarding plan）
```

关键三段：

| 轮 | 动作 | 结果 |
|---|---|---|
| round-09 | `record_finding` | **被拒**：`finding_evidence_not_delivered_or_cited` |
| round-10 | 报文带拒绝通知，模型重发 `record_finding` | **成功** |
| round-11/12 | 模型两次输出不可解析 | `invocation_invalid_output` → blocked |

round-10 的报文本片段：

> previous action was refused as finding_admission: finding_evidence_not_delivered_or_cited.
> This round is your one corrective turn: fix that specific problem, or finish and state what remains.

救回的成果与原始字节一致：carol(guest) 与 alice 对 reviewer 组文档 `ziuWn92ku3hz9I8T`
均返回 200、189 字节、`same_body=true`、都含 `internal_note`；severity medium，
问题状态 `answered`、outcome `supports`。

**这是本会话第一次由机制（而不是运气）把一次拒绝变成成果。**

## 3. 它救不了的那一类

round-11/12 是**输出不可解析**（`invocation_invalid_output`），走的是既有的修正通道，
而那条通道每次运行只有一次机会、且只对窄白名单开放；两次都没解析出来，运行终止。

所以现在的失败谱系是：

| 类别 | 处理 | 现状 |
|---|---|---|
| 动作被拒（可修复） | **新机制**：一次修正回合 | 已验证可救回 |
| 输出不可解析 | 既有修正通道（窄白名单、一次） | 本次两次都失败，仍会终止 |
| 容量/预算 | `budget_exhausted` | 已如实标注 |

## 4. 对验收的影响

- `683acb9` 是本会话第三处“由真实运行证明有效”的改动（前两处：`b994f1d` 便宜提议、
  `a6ba9dd` 三态提醒）。
- 但**不要过度外推**：这是单次验证，只证明“拒绝后可修正”这条路径通，不证明
  所有协议终止都能救回。
- 覆盖 3/4 且主缺陷落库，是 `docs` 系列里质量较高的一次（仅次于 cover-001 的 4/4）。

## 5. 局限

- 单实例；`RefusalUsed` 只允许一次，第二次同类拒绝仍会终止（本次没触发）。
- 输出不可解析这一类没有改动，仍是终止源；若要覆盖，需要放宽那条窄白名单或换更强的解析回退。

原始材料：`work/docs-rules-003/`。
