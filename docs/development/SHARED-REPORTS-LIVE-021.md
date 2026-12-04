# `shared-reports-live-021`：第二个对象形状上的两个新发现

2026-12-04，`shared-reports-live@1`，HEAD `00b3235`（本文件记录的两处修复在运行之后才提交）。
对象：两个租户共享报告的合成服务，`mira`（northwind-lab）与 `oren`（southwind-lab），
两份报告，真相表里 **1 份有跨租户泄露**（`UduqGD5OHmOuS4ba`，northwind 的报告对 oren 返回 `tenant_details`）。

## 1. 运行事实

```
state=finished  reason=model_finished
model_calls=8 / 12      tool_executions=2 / 6      cost ≈ ¥0.126
动作：catalog → inspect_item(southwind 报告) → 4×check → finish
```

## 2. 覆盖：只看了安全的那一份

它读的是 `pmtekq8k5OZDywQ1`（southwind-lab，**safe**），观察结果与真相一致：
mira 145 字节、无 `tenant_details`；oren 209 字节、有。判断正确。

但它**没有读** `UduqGD5OHmOuS4ba`（唯一有缺陷的那份），收尾明确写
“未读取，因同模板同机制，属未验证的相似性假设”。此时还剩 **4 次执行、4 次调用**。

这印证了文档对象上的同一模式：**一个对象确认机制后就收手**，与额度无关——
这次对象只有两份报告、额度用了三分之一。

## 3. 新发现一：总结声称记录了 Finding，实际没有

第 8 轮的 thought 与收尾 summary 都写“已记录 Finding（supports）”，但：

- 8 轮的动作是 `act / propose / act / check×4 / finish`，**从未出现 `record_finding`**；
- `model-findings.json` 为空；
- `product-review-report.md` 里 `Candidate` 出现 **0 次**；
- 问题状态是 `answered`。

也就是说，它把“问题结案为 answered”当成了“成果已登记”。
按 `ACCEPTANCE-RESEARCH-2026-12-02.md`，这属于**报告一致性不通过**
（总结说成果在册，账本里没有）。这是本次会话第一次真正触发该判据的不通过条件。

### 已修（`d5815b4`）

`recorded_findings` 为空时会被 `omitempty` 从报文里省掉，“没有”和“没提”无法区分。
现在逐轮提醒按实际情况二选一：

- 没有成果：`No finding is recorded yet; an answered question is not a recorded finding, ...`
- 已有成果：原来的 `Save supported security findings with record_finding before finish.`

单测 `TestRoundMessageSaysWhenNoFindingIsRecordedYet` 覆盖两种取值。

## 4. 新发现二：安全对象上的“结论正确、覆盖不全”

它对**安全的那份报告**给出了与真相一致的结论，没有编造缺陷（无假阳性）；
但把“同模板同机制”当作跳过另一份的理由，而那份恰恰是唯一有缺陷的。
这与文档对象上“假设未验证”属同一类研究纪律问题。

## 5. 对验收草案的影响

`docs/development/ACCEPTANCE-SUMMARY-2026-12-04.md` 的 3.4 报告一致性原先写“通过”，
依据只有文档对象的三次运行。现在有了反例：本条判据在第二个对象上**不通过**（修复有待下一次运行验证）。
草案需要按此更新，不能把“通过”留在纸面上。

## 6. 局限

- 单次实例；`UduqGD5OHmOuS4ba` 是否会被发现未知。
- 修复（`d5815b4`）只改了提醒文本，是否真的阻止“假称已登记”需要下一次运行验证。

原始材料：`work/shared-reports-live-021/`。
