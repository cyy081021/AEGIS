# `docs-archive-003`：把调用额度提到 14 反而更差

2026-12-04，`docs-archive@1`，`8d2462d` + 一次性把 `CALLS` 从 12 提到 14（声明过的上限内：
14 × 保守口径 ≈ ¥4.84 ≤ ¥5）。目的是回答上一轮留下的问题：
**额度是不是覆盖的真正瓶颈？**

## 1. 运行事实

```
state=finished  reason=question_budget_reached
model_calls=14 / 14（用尽）   tool_executions=4 / 6   cost ≈ ¥0.307
catalog → session_state → inspect_item(roadmap) → inspect_item(review checklist)
覆盖 2/4（两份干净文档）；唯一缺陷 retired glossary 未读
findings: 0
**没有收尾总结**（review 报告里没有 "Model summary" 段）
```

## 2. 14 次调用花在哪

```
r1  propose   r2  act catalog      r3  check(目录)   r4  check(目录，重复)
r5  act session_state              r6  propose(第二个问题)
r7  act inspect_item(roadmap)      r8  check(obs:4)  r9  check(obs:4)  r10 check(obs:4)
r11 propose(第三个问题)            r12 act inspect_item(review checklist)
r13 check(obs:5)                   r14 check(obs:5)
```

三次 `propose`、六次 `check`、四次 `act`。**一半以上的调用花在检查记录上**，
其中 r3/r4 对同一条目录观察各记一次、r8–r10 对同一条 obs:4 记了三次、r13/r14 对 obs:5 记了两次。

## 3. 结论：瓶颈不是额度，是“一个问题要多少检查 × 提几个问题”

协议规定一轮一个检查（`check` 每轮只能报一条），所以：

- 一个声明 4 项检查的问题 ≈ 1 propose + 4 check = 5 次调用；
- 读一份文档 ≈ 1 act + 1 check = 2 次调用；
- 因此“4 份文档 + 2 个问题”≈ 8 + 10 = 18 次，14 次根本不够。

12 次那次（`docs-archive-002`）至少**跑到了 finish**，有诚实的覆盖说明；
这次 14 次反而在 `question_budget_reached` 上结束，**连收尾总结都没有**——
模型会把额度用到尽，多给的两次被检查吃掉了，没有留给“收尾”这一步。

## 4. 处置

已把 `CALLS` 改回 12，理由如上：多给两次没有改善覆盖，还丢掉了覆盖说明。
这是一次单样本对照，机制清楚（检查轮次贪吃），但仍应记为“一次实验”，
不宜写成“12 必然优于 14”。

## 5. 对验收的意义

- “覆盖不足是因为额度”这个说法要修正：额度只是表面约束，
  真正吃掉额度的是**问题声明里的检查项数量**和**提几个问题**。
- 覆盖说明这一项在 003 上不成立（没有收尾总结），在 002 上成立。
  所以同一对象、同一批参数，覆盖说明也会随实例波动。
- 归档类缺陷仍是 1/10（`docs-archive-001` 触达，002、003 未读）。

原始材料：`work/docs-archive-003/`。
