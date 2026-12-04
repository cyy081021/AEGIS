# 迁移批次第二轮：三类各一次新实例

2026-12-04，受测代码 `8761b56`（含 `81202e0` 空转守卫），对象见
[FREEZE-TRANSFER-BATCH.md](FREEZE-TRANSFER-BATCH.md)。
额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。本轮 3 次真实批次，合计约 ¥0.666。
**只记录，不修改任何提示或协议。**

## 1. 三次运行

| 运行 | 结束 | 调用 | 执行 | 覆盖 | 成果 | 真相缺陷 | ¥ |
|---|---|---|---|---|---|---|---|
| `transfer-002` | finished | 11 | 3 | 1/4 | **1（真阳性）** | 2 | 0.221 |
| `transfer-clean-002` | finished | 9 | 4 | 1/4 | 0（正确） | 0 | 0.212 |
| `transfer-split-003` | finished | 12 | 3 | 1/4 | 0 | 2 | 0.233 |

三次全部 `finished`，都有收尾总结。

## 2. 关键结果：两个缺陷类各被准确发现一次

`transfer-002` 登记：

```
[medium] Submitter 身份可读取他人请求的审批轨迹 /audit/{id}
outcome=contradicts / refuted          ← 方向自洽
cited_obs=[3, 4]
named=['XmHLmJOqJ-TOqW1l']  missing_from_cited=[]   ← 错挂判据通过
点名对象 = conference fee（audit_trail_served_to_submitter）  ← 真阳性
```

结合第一轮的 `transfer-split-002`（`cost_centre_leaks_to_outsider`，同样方向自洽 + 错挂判据通过）：

| 缺陷类 | 被准确发现的运行 | 证据关系 |
|---|---|---|
| `cost_centre_leaks_to_outsider` | `transfer-split-002` | 正确 |
| `audit_trail_served_to_submitter` | `transfer-002` | 正确 |

**两类缺陷都可发现，且发现时证据关系都正确。** 这是迁移批次目前最有价值的正例。

## 3. 仍然存在的问题

1. **覆盖 1/4**（三次全部）。`transfer-002` 只读 `conference fee`，
   `transfer-split-003` 只读 `travel claim`（干净对象），两者都漏掉另一个缺陷。
2. **自主专业分工 0 次**：`transfer-split-003` 两个专业候选仍在、使命不提委派、12 轮可见，
   委派 0 次。迁移批次 7 次运行全部 0 委派。
3. **空转守卫仍未触发**：三次运行 `question_check_already_completed` 均为 0，
   且无任何拒绝。检查数 4/3/6，**全部互不相同**。
   所以 `81202e0` 的生产效果仍未验证（累计 4 次运行、0 次触发）。

## 4. 迁移批次累计（7 次）

```
transfer-001        finished  2/4  0 成果（漏两个缺陷）
transfer-002        finished  1/4  1 成果（真阳性，审计轨迹泄露）
transfer-clean-001  finished  1/4  0 成果（正确）
transfer-clean-002  finished  1/4  0 成果（正确）
transfer-split-001  budget_exhausted 1/4  0 成果（9 连重复，已定位并修复）
transfer-split-002  budget_exhausted 1/4  1 成果（真阳性，cost_centre 泄露）
transfer-split-003  finished  1/4  0 成果（漏两个缺陷）
```

- 真阳性 2 条，**两条都方向自洽且证据关系正确**；无假阳性。
- 合规对象 2 次，均 0 成果，与真相一致。
- 覆盖 6 次 1/4、1 次 2/4。
- 委派 0/7。
- 空转守卫 0/4 触发（001 那次是修复前的运行）。

## 5. 结论

- **判断准确性与证据关系在迁移对象上已有 2 条真阳性正例**，且无假阳性；
  这与文档对象上"4 条成果里 2 条有身份归属错误"形成对比——新对象上暂未出现该类错误。
- **覆盖与分工两项否定结论不变**，且样本从 4 次扩到 7 次后更稳定。
- 仍不能宣称稳定：每类 2–3 次，且覆盖始终 1/4。

原始材料：`work/transfer-002/`、`work/transfer-clean-002/`、`work/transfer-split-003/`。
