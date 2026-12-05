# 第二个缺陷 4/4 未被发现：两类不同的原因

2026-12-06。**外部模型调用 0**。
案例：`docs-live-v8-001…004`。truth 里有两个缺陷，每个运行只查了其中一个。

| 运行 | 查到的缺陷 | 漏掉的缺陷 | 结束 | 剩余 |
|---|---|---|---|---|
| v8-001 | retired glossary | onboarding plan | finished | 0（12/12） |
| v8-002 | retired glossary | onboarding plan | budget_exhausted | 0 |
| v8-003 | retired glossary | onboarding plan | finished | **3 次调用、2 次执行** |
| v8-004 | onboarding plan | retired glossary | finished | 1 |

## 1. v8-003：对自身工具能力的错误推断（提前停止）

round-09 的收尾理由：

> 剩余 2 次执行与 3 次模型调用，但已覆盖目录中全部四个文档中的两个…
> 另两个 reviewer 组文档未检查；**不过 inspect_item 模板固定为 alice+carol 两身份，
> 无法检验 bob 组文档的组内/组外差异**…继续执行信息增量低。

**它对模板的描述是对的，推断是错的。**

缺陷 `note_leaks_to_outsider` 正是 **carol（guest）读到 reviewer 组文档的 internal_note**——
用 alice+carol 模板**正好能测出来**。它把"无法构造 bob 组内对照"
误当成"无法检验 reviewer 组文档"，于是放弃了两个 reviewer 组文档，
其中一个（onboarding plan）就是缺陷所在。

**这个前提被同一批次的 v8-004 直接证伪**：

```
v8-004 exec → onboarding plan（bob/reviewer）
SAVED [medium] guest 身份可读取 reviewer 组文档的 internal_note 字段  q=refuted
```

**同一工具、同一模板、同一批次——v8-004 做到了 v8-003 声称做不到的事。**

这与 `transfer-divided-006` 的 Worker 同类：Worker 也声称
「`inspect_audit` 模板固定为 `/requests/{id}`，无法指向 `/audit`」，
随后就用它成功查了 `/audit`。**对自己的工具有错误信念，动作却可能正确。**

## 2. v8-001：调用分配低效（预算耗尽）

rounds 4、5、6 是**三条 check 全部落在 obs:3 上**：

```
round-04  check reproduce/supports  ev=obs:3
round-05  check exclude/supports    ev=obs:3
round-06  check attribute/supports  ev=obs:3
```

**3 次调用用在同一条观察上**，之后才 record_finding、再查第二个对象。
预算 12/12 耗尽，剩两个对象未读。

这与 `COVERAGE-ARITHMETIC.md` 的算术一致：零绕路才够覆盖，
而它把 3 次调用花在同一条观察的三种检查上。

## 3. 本轮没有改代码

- v8-003 的错误前提是**判断问题**：状态里模板信息已送达（它的 thought 复述正确），
  缺的是正确推断。
- v8-001 是**分配问题**：不是额度不足（12 次对 4 个对象本可覆盖），
  而是把调用集中在一条观察上。
- 用户已排除"扩容量"与"新建调度框架"；这两类都需要研究策略层面的改变，
  **不属于我可以单方面加的措辞**。

## 4. 一个值得记下的对照

同一个模板、同一批次：

| 运行 | 对模板的判断 | 结果 |
|---|---|---|
| v8-003 | 「无法检验 reviewer 组文档」→ 放弃 | **漏掉缺陷** |
| v8-004 | 用同一模板查了 reviewer 组文档 | **发现缺陷** |

**能力差异不在工具，在判断。** 这也说明"加一条工具说明"不会改变结果——
两个运行看到的模板信息完全相同。

## 5. 状态

| 项 | 之前 | 现在 |
|---|---|---|
| `finding_evidence_not_delivered_or_cited` | v8 **0 次** | 保持 |
| 覆盖 | 2–3/4 | **2–3/4**（未变） |
| 第二个缺陷 | 4/4 未发现 | **4/4 未发现**；定位到两类原因：工具能力误推断（v8-003）、调用分配集中（v8-001） |
| 查得充分 | 未解决 | **未解决** |

## 6. 诚实的限制

- 两类原因各只有 1 个已验证案例。
- 「错误推断工具能力」的普遍性**无法自动量化**——
  此前已证明关键词配对会产生假阳性（见 `FALSE-COVERAGE-CLAIM-ATTEMPT.md`）。
- v8-002 是 `budget_exhausted`，**没有收尾总结**（已确认的规律：0/6）。

原始材料：`work/docs-live-v8-001/`、`docs-live-v8-003/`、`docs-live-v8-004/`。
