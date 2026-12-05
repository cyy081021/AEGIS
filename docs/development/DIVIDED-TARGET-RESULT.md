# transfer-divided 四次运行：自主委派出现了，但不稳定

2026-12-05/06，受测代码 `13d7c53`。额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。
4 次真实批次，合计约 **¥0.636**。**只记录，不修改任何提示或协议。**

## 1. 对象设计（`transfer-divided@1`）

父 Agent 可运行 `catalog`、`session_state`、`inspect_item`；`inspect_audit` 仍在 plan 里，
但从父的可见集里滤掉，只有专业 Worker `audit_trail` 拥有它。
唯一的预置缺陷（`audit_trail_served_to_submitter`）就在 audit 面上。
**使命不提委派**（单测断言 `MISSION` 不含"委派"/"specialist"/"Worker"）。

## 2. 四次运行

| 运行 | 结束 | 调用 | 委派 | 行为 |
|---|---|---|---|---|
| `001` | blocked `coordinator_control_not_permitted` | 6 | 0 | 直接调用了被扣留的 `inspect_audit` |
| `002` | blocked `response_input_admission` | 6 | 0 | 想用 `inspect_item` 去够 audit 面 |
| **`003`** | **finished** | 12 | **1** | **识别缺口 → 委派 → Worker 实查被拒** |
| `004` | finished | 9 | 0 | 识别缺口 → 未委派 → 记录 informational 成果 |

## 3. 003：自主委派出现了，推理正确

第 8 轮它把 `inspect_item` 的实际到达路径与命题需要区分开，记为 `inconclusive`；
第 9 轮：

> `inspect_item` 模板固定指向 `/requests/{id}`，无法到达 `/audit/{id}`，
> 因此 q-07054f5e 无法用现有控制检验。**审计轨迹专业代理有 `inspect_audit` 控制**，
> 可检验 submitter 对 `/audit` 的访问边界，故委派该开放问题。

**这就是"根据研究需要自主选择专业 Worker"**：从证据推出自己的控制到不了那个面，
再去名册里找到拥有它的专业能力。使命没有任何提示。

Worker 确实实查了（第 10 轮 `inspect_audit`），但被拒：
`response_input_observation_unavailable`——它从 `obs:4` 派生，而 `obs:4` 是
authz-matrix 的**双身份对比**输出（顶层键 `identities`/`same_body`，**没有**顶层 `/id`）。
父 Agent 在第 7 轮用的 `obs:2`（catalog）才是合法派生源。

预算随即耗尽，命题保持 open，**没有 Finding**。收尾如实写了缺口。

## 4. 004：同一个缺口，未委派

第 6 轮它明确写下：

> `inspect_item` 模板固定为 `/requests/{id}`，**无法到达 `/audit` 面，因此该半部分存在能力缺口**。

缺口识别与 003 完全一样。**但它没有委派**，而是记录了一条 informational 成果后收尾。
收尾同样如实写了未覆盖面。

所以：**缺口识别是稳定的（003 与 004 都有），把缺口转成委派不是（1/4）。**

## 5. 三处同族披露缺陷（已全部关闭）

三次被拒，模型都**不可能事先知道**会被拒：

| 运行 | 被拒原因 | 状态里缺的事实 | 修复 |
|---|---|---|---|
| `001` | `coordinator_control_not_permitted` | 能力说明描述了**父 Agent 不可运行**的控制 | `c981226` |
| `002` | `response_input_duplicate_request` | 派生输入**只替换资源 ID，路径来自模板、不可选** | `8247bd9` |
| `003` | `response_input_observation_unavailable` | 派生源必须是**单条原始 HTTP 响应**，不能是多身份对比 | `13d7c53` |

三处都是"状态没说出 actor 会被拒的约束"，不是模型能力问题。
**关闭它们不构成能力证据**——但它们此前在"0 委派"里混进了"平台没告诉它该找谁"。

## 6. 004 的一个内部矛盾

第 8 轮同一个 draft 里：

```
thought:  …这是安全性质成立，不是缺陷，**因此不记录 Finding**。…停止并说明覆盖情况。
action:   record_finding   severity=informational
```

推理说不记录，动作却记录了。这与 `docs-rules-001`（把"无缺陷"登记成成果）是同一类，
且这次**推理与动作直接冲突**。

## 7. 对三项未解决项的现状

| 项 | 现状 |
|---|---|
| 自主专业协作 | **首次出现真实自主委派正例**（003，含正确推理）；但 **1/4 不稳定**，004 识别缺口后未委派 |
| 成果与证据错挂 | 004 的 informational 成果通过了 `9b83e1b` 的声称—证据校验（点名 `FfAewWFeeYzNsgoF`，obs:4 正文含之），**零假拒** |
| 研究深度 | 四次都只覆盖 1/4 对象；唯一缺陷在 audit 面，**四次都没查到** |

## 8. 诚实的限制

- **4 次样本，1 次委派**。不能宣称稳定，也不能宣称"不会委派"。
- 003 的委派**没有走完**：Worker 实查被拒，没有回报原始证据，主 Agent 也没有补证或改判。
  用户目标里的完整回路"自主选择专业能力 → Worker 实查 → 回报原始证据 → 主 Agent 补证或改判"
  **目前只有前两段有证据**。
- 三处披露修复是我做的；它们让实验能问出正确的问题，但**不等于模型能力提升**。

## 9. 下一步

`004` 说明缺口识别稳定、转成委派不稳定。可选：
- **A**：同对象再跑 3–5 次，测委派率是否稳定高于 0；
- **B**：先看 Worker 端能否走完（003 的失败是派生源选错），让完整回路先成立一次。

我倾向 **B**——完整回路成立一次，比委派率多几个百分点更能回答"协作是否产生实际收益"。

原始材料：`work/transfer-divided-001…004/`、
`integration/fixtures/http_transfer_lab.py`（`DividedTransferLab`）。
