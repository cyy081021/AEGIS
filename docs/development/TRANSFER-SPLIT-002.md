# `transfer-split-002`：守卫未被触发，但拿到第一条证据关系正确的真阳性

2026-12-04，受测代码 `81202e0`（含窄判据重复检查拒绝），对象 `transfer-split@1` 新实例。
额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。本轮 1 次真实批次，¥0.244。

## 1. 重复检查守卫：未被触发，因此**未验证**

```
checks: 5    distinct (kind, evidence, outcome): 5    repeated identical: 无
service.log: question_check_already_completed × 0    check rejected × 0
```

五次检查是 `reproduce/obs:2`、`attribute/obs:3`、`reproduce/obs:3(contradicts)`、
`reproduce/obs:5`、`exclude/obs:5`——**没有一次空转重复**，守卫因此一次都没被触发。

所以本轮只能结论：

- **无回归**：正常流程不受影响，检查仍可升级 outcome（`reproduce` 从 obs:3 的 contradicts
  到 obs:5 的 supports）与换新证据；
- **守卫在生产中是否生效：未验证**。`transfer-split-001` 那种 9 连重复这次没有出现，
  无法区分是守卫起了作用还是模型这次没那样做。

需要一次真的发生重复的运行才能验证；我不会为了触发它而人为制造。

## 2. 成果：迁移批次里第一条三方面都对的

```
[medium] submitter 可读取非本人请求的 cost_centre 字段
outcome=contradicts   question state=refuted          ← 方向自洽
cited evidence: observation 3
identifiers named: TUSYvrY5J6DQzm4e
missing from cited observation bodies: 无               ← 错挂判据通过
真相：client dinner = cost_centre_leaks_to_outsider，id=TUSYvrY5J6DQzm4e  ← 真阳性
```

这是自 `docs-rules-003` 错挂以来，第一条同时满足"方向自洽 + 命名标识出现在所引证据中 +
与真相一致"的成果。

## 3. 仍然存在的问题

1. **覆盖 1/4**：只读了 `client dinner`（两个面都读）。第二个缺陷
   `conference fee`（`audit_trail_served_to_submitter`）完全没读。
2. **`budget_exhausted`**：12 次调用用尽，无收尾总结。
3. **命题是复合的**：「不应看到 cost_centre **且** submitter 对 /audit 必须被拒绝」，
   一个 `reproduce/contradicts` 就推翻了它——这在逻辑上只说明其中一支。
   与 `docs-rules-003`、`docs-live-010` 的 OR/AND 命题属同类问题。
4. **委派 0 次**：两个专业候选仍在，12 轮里仍未自发分工（与 001 一致）。
5. `exclude`、`mechanism` 两条检查未执行就记录了成果（协议允许：决定性反例可提前结案）。

## 4. 结论

- 窄判据守卫：**安全（无回归），但生产效果未验证**。
- 迁移批次现在有了一条证据关系正确的真阳性；但覆盖（1/4）与分工（0 次）两项否定结论不变。
- 仍不能宣称稳定：这是三类对象各 1–2 次的样本。

## 5. 待办

- 守卫的生产验证：等一次自然发生重复的运行，不人为制造。
- 成果证据—声称对应关系校验：仍未实施（需授权，且需在准入事务里读观察正文）。
  本轮的成果恰好通过该判据，说明它不会误拒这一类。

原始材料：`work/transfer-split-002/`。
