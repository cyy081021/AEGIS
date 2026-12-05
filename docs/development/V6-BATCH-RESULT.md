# v6 批次：措辞改动后的行为改变可测量，但缺陷仍未找全

2026-12-06，受测代码 `5d2e0ef`。额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。
4 次真实批次（`docs` 目标，避开 cover 形状的 pin 上限）。**只记录，不修改任何提示或协议。**

## 1. 核心度量：登记成果后是否继续

| 运行 | 结束 | 调用 | 覆盖 | 成果 | record_finding 轮 | **之后是否立即 finish** | 剩余调用 |
|---|---|---|---|---|---|---|---|
| `docs-live-v6-001` | blocked `question_step_rejected` | 10 | 3/4 | 0 | 9 | **否** | 2 |
| `docs-live-v6-002` | finished | 11 | 2/4 | 1 | 5 | **否** | 6 |
| `docs-live-v6-003` | budget_exhausted | 12 | 2/4 | 1 | 8 | **否** | 3 |
| `docs-live-v6-004` | finished | 11 | 3/4 | 1 | 9 | **否** | 2 |

**4/4 都没有立即 finish。**

对照历史基线（`7fae0ec` 之前，23 次登记成果并 finished 的运行）：

```
立即 finish        19/23 = 82.6%
平均剩余调用       4.9
```

若真实率仍是 82.6%，4 次全部不立即 finish 的概率约 `(1-0.826)^4 ≈ 0.0009`。
**行为改变不太可能是偶然。**

## 2. 继续的轮次用在了查更多对象上

| 运行 | record_finding 之后的轮次 |
|---|---|
| v6-002 | `inspect_item` → `propose` → `inspect_item` → check ×2 |
| v6-003 | `inspect_item` → `propose` → check ×2 |
| v6-004 | `inspect_item` → finish |

**三次都继续执行了 `inspect_item`**，不是只记 check。这正是 `7fae0ec` 想要的：
登记成果不作为研究终点。

## 3. 但覆盖只小幅改善，缺陷仍找不全

| 指标 | v6 | 此前批次 |
|---|---|---|
| 覆盖 | 3/4、2/4、2/4、3/4（均 2.5） | v2 1/4；v3 3/4；v4 1/4、2/4；v5 1/4、2/4 |
| 成果 | 0、1、1、1 | — |
| **缺陷检查从未被记录** | **1/4**（v6-004 的 obs:7 retired glossary） | 历史 24.2% |

**`note_leaks_to_outsider`（onboarding plan）4/4 未被发现**：

- v6-002 / v6-003 / v6-004 都只找到归档缺陷
- v6-004 的收尾明确写着「onboarding plan（reviewer，bob）—未查，预算耗尽」
- v6-001 查了 onboarding plan（obs 已在 `defect objects examined` 里）且**被 check 引用**，
  但最终 0 成果——它被 `finding_question_not_supported` 拒绝

**所以"继续研究"改善了，但"优先查高价值对象"仍不稳定。**

## 4. 两条拒绝

| 运行 | 拒绝 | 说明 |
|---|---|---|
| v6-001 | `finding_question_not_supported` | 成果挂到了未结案的问题上——`8fd2205` 的指引已送达仍发生 |
| v6-001 | `question_check_was_not_declared` | **新观察到的原因**：check 用了一个未在命题里声明的检查种类 |

## 5. 归因的限制（必须说清）

- **4 个样本**，全部 `docs` 目标；历史基线的 23 次跨多个目标与多个版本。
- `7fae0ec` 之后我还改过 `8fd2205`（record_finding 指引），
  **两者都影响 record_finding 之后的行为，无法分开归因**。
- v6-003 是 `budget_exhausted`，按上一轮确认的事实，**它没有收尾总结**（0/6 的规律）。

## 6. 状态更新

| 项 | 之前 | 现在 |
|---|---|---|
| 登记成果后立即 finish | 82.6%（19/23），均剩 4.9 次 | **本批次 0/4**；3/3 继续执行了 `inspect_item` |
| 覆盖 | 1–2/4 常见 | **2–3/4**（均 2.5） |
| 缺陷检查从未被记录 | 24.2% | **1/4**（样本小） |
| 查得充分 | 未解决 | **未解决**——`note_leaks_to_outsider` 4/4 未发现 |

## 7. 诚实的限制

- 4 次样本；归因无法与 `8fd2205` 分开。
- 覆盖与缺陷发现**没有随"继续研究"同步改善**——
  说明瓶颈不只在"是否继续"，还在"继续查什么"。
- `question_check_was_not_declared` 是首次观察到的拒绝原因，未分析。

原始材料：`work/docs-live-v6-001…004/`。
