# v3 验证批次：指引生效，覆盖改善，并定位一处"有证据却不记检查"

2026-12-06，受测代码 `8fd2205`。额度 12 次调用 / 6 次执行 / 163840 字节 / ≤¥5。
3 次真实批次，合计约 **¥0.836**。**只记录，不修改任何提示或协议。**

## 1. 三次运行（与 v2 批次同配置，可直接对比）

| 运行 | 结束 | 调用 | 覆盖 | 成果 | ¥ |
|---|---|---|---|---|---|
| `docs-cover-v3-001` | finished | 12 | **4/4** | 1（真阳性） | 0.352 |
| `docs-cover-v3-002` | **blocked** `observation_context_rejected` | 10 | **4/4** | 0 | 0.250 |
| `docs-live-v3-001` | finished | 10 | **3/4** | 1（真阳性） | 0.234 |

对照 v2 批次（同配置、指引未改）：

| | v2 覆盖 | v3 覆盖 |
|---|---|---|
| cover | 2/4、2/4 | **4/4**、**4/4** |
| docs | 1/4 | **3/4** |

## 2. 上一轮指引改动的验证结果

`8fd2205` 增加的是「成果必须描述所命名问题所指的问题；证据显示的问题若无问题覆盖，先提问题并检查」。

**三次运行中没有一次把成果挂到无关问题上。** 两条成果都正确挂载：

```
docs-cover-v3-001  q-2bc6bc99b90c  outcome=contradicts  q_state=refuted
                   ev=[material 2, observation 4, 5, 3]
docs-live-v3-001   q-dac56c10692c  outcome=contradicts  q_state=refuted
                   ev=[material 2, observation 3]
```

对照 `docs-cover-v2-002` 的 `finding_question_not_supported` 拒绝——**该失败模式本批次未复现**。

样本只有 3 次，且两次 cover 使命相同，**不能宣称稳定**。

## 3. 一处需要更正我自己的判断

我在分析中途认为 `docs-cover-v3-002` round 9 存在 **check 层证据错挂**（`evidence: obs:6` 而 basis 描述另一份文档）。
**这是错的。** 观察编号从 2 开始，所以：

```
exec 1 catalog       obs:2
exec 5 retired       obs:6   ← round 9 引用的就是这一条
exec 6 onboarding    obs:7
```

round 9 的 basis（`GET /docs/HqHJNVoHwlHylSra`，alice 有 internal_note、carol 无）与 **obs:6 完全一致**。
**没有 check 层错挂。撤回该判断。**

顺带量化了这个检测在历史语料上的规模（223 条可解析的 check，149 条点名了生成 ID，
其中 11 条点名的 ID 不在所引观察正文里，7.4%）——但既然本例不在其中，
**这 11 条需要逐条复核后才能判断是否真错挂**，我没有做。

## 4. 真正的问题：有证据却不记检查

`docs-cover-v3-002` 的实际经过：

| 轮 | 动作 | 说明 |
|---|---|---|
| 8 | `inspect_item` `/documents/2/id` | **意图是查归档文档**（thought 写明「先取第3份文档…检验归档文档」），但目录顺序打乱，解析到 **onboarding plan** |
| 9 | `check attribute/supports` **ev=obs:6** | 检查的是 **retired glossary**（上一轮那条，符合它预期），**对刚收到的 obs:7 没有记录任何检查** |
| 10 | `inspect_item` | 认为 onboarding plan「从未单独检查」，去重查 → 被拒 `observation_context_rejected` |

**obs:7 已送达 round 9**（逐条核对：`obs:7`、`CiJITgzJcnpLz5Hk`、`onboarding plan` 均在消息里），
其内容是：

```
alice: 200  body_keys=[archived, body, group, id, internal_note, owner, title]
carol: 200  body_keys=[archived, body, group, id, internal_note, owner, title]
same_body=True
```

**guest 与组外身份都拿到了 `internal_note`——正是缺陷 `note_leaks_to_outsider`。**

模型**检查了符合它预期的那条观察，忽略了刚收到的那条**；随后又想重查同一对象，
说明它没有把刚收到的观察登记进自己的覆盖认知。缺陷因此被漏掉。

这是"查得是否充分"最尖锐的一次表现：**证据在手，未被记录。**

## 5. 为什么本轮不加门

- obs:7 **已送达**，信息不是缺口。
- "每条观察都必须记检查"是**研究策略变更**，不是你授权的范围；且有的观察确实无需检查。
- round 10 的 `observation_context_rejected` 来自 `advance.go:930`（`FreezeV2` 准入），
  与本轮改动无关；该拒绝使一次 4/4 覆盖的运行未能收尾，**值得单独查**。

## 6. 状态更新

| 项 | 之前 | 现在 |
|---|---|---|
| 新发现进入正确问题 | 指引已加、未验证 | **本批次未复现该失败模式**（3 次，样本小） |
| 成果—证据对应（`9b83e1b`） | 未在真实运行中验证 | **已验证不假拒**：两条真阳性成果均通过 |
| 覆盖 | v2：1–2/4 | **v3：3–4/4**（1 批，样本小） |
| 查得充分 | 未解决 | **未解决**，且定位到"证据已送达却未记检查"这一具体形态 |

## 7. 诚实的限制

- **3 次样本**，与 v2 的 3 次对比；覆盖改善可能是方差，不能归因于那一处指引改动
  （它只影响 `record_finding`，不影响覆盖决策）。
- `docs-cover-v3-002` 被 block，**没有收尾总结**；它的 4/4 是执行层面的覆盖，不是结论层面的。
- 两条成果都是真阳性，但**两次运行都漏掉了第二个缺陷**（v3-001 在 round 11 发现 `reproduce/contradicts`
  却因预算未登记；v3-002 漏掉 onboarding plan）。
- 历史语料里 11 条 check 的 ID 不匹配**未逐条复核**，不能据此断言 check 层错挂率。

原始材料：`work/docs-cover-v3-001/`、`docs-cover-v3-002/`、`docs-live-v3-001/`。
