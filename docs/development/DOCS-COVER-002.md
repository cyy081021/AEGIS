# `docs-cover-002`：成果已落库，随后被一次引用错配终止

2026-12-04，`docs-cover@1`（要求逐份结论）+ `b994f1d`（便宜提议）。目的是看两个杠杆能否叠加。

## 1. 运行事实

```
blocked / response_input_source_mismatch   8 次调用   4 次执行   ¥0.19 级别
catalog → session_state → inspect ×2（round 4、7）· round 6 记录 Finding · round 8 被拒
```

## 2. 先说成果：正确落库了

```
[low] 归档文档仍出现在公开目录且对 guest 可读
impact: guest carol 可读取归档文档 pvXWXFCKf9ylOdGV 的 title/owner/group/**body**/archived，
        超出"归档仅所有者可读"的声明；internal_note 未被泄露。
```

这是**第二次**准确登记归档类缺陷（第一次是 `docs-live-011`），而且这次还把“便笺没泄露”与
“正文可读”分开写清楚了。它在被拒之前已经落库，`model-findings.json` 1 条、复核报告 1 个候选。

## 3. 再说失败：映射给了，它没用

round-8 的报文里，逐轮映射明确写着：

```
Observation labels and their citation this turn: obs:2=citation 8, obs:3=citation 6,
                                                obs:4=citation 4, obs:6=citation 2
```

它的动作是 `source_observation: "obs:2"`、`citations: [2]`。
`obs:2` 的当前 citation 是 **8**，而 **2** 是 `obs:6`（`inspect_item-a4-observation`）。
也就是它把列表里最后一项的号码拿来用了。

所以 `8d2462d` 的披露**做到了该做的**（信息在报文里、且当轮正确），
这次失败是模型把映射读错了，不是系统没给。

## 4. 这类失败的分量

`response_input_source_mismatch` 已经终止过 5 次运行（narrow-013/015/022、archive-001、本次），
其中两次（archive-001、本次）都发生在“已经看到缺陷”之后。设计上它被明确列为**不可修正**
（`correction_test.go:82-87`），所以一次判读失误就是整批终止。

现有证据支持两条改法，但都涉及产品决定：

1. **把 `source_observation` 作为权威定位**：动作已经用 `obs:N` 指定了观察，
   citations 只用于审计；若 citations 缺该观察的当前序号，可在动作上补齐而不是拒绝。
   弱点是放松了“模型必须自己写对引用”的要求。
2. **把它纳入可修正白名单**：一次修正回合带原因重试。与现有注释冲突
   （原文理由是“无法证明整条动作在别处都合规”），但五次终止说明代价很大。

本轮只记录，不改判定。

## 5. 对验收的影响

- 归档类：**已触达 5/14、已登记 3/14、其中 2 次影响准确**（`011`、`cover-002`）。
  该类缺陷现在可以确认是“可发现、可准确描述”的。
- 引用错配仍然是**单次运行损失的最大来源**，且披露式修复不足以消除。
- 覆盖 2/4；本轮 4 次执行里有 2 次用于读文档、1 次 session、1 次 catalog。

## 6. 局限

- 单实例；两个杠杆（便宜提议 + 覆盖要求）叠加只跑了这一次，且中途被终止，不能据此判断组合效果。
- 被拒的那一步只是想读第三份文档，说明“继续读”的意愿这次是有的。

原始材料：`work/docs-cover-002/`。
