# `docs-archive-001`：归档类缺陷第一次被看见，然后被一次引用错配葬送

2026-12-04，新批次 `docs-archive@1`。对象是 `ArchiveOnlyLab`：同一服务，只留一个缺陷——
**归档文档仍被列出、并对任何身份（含 guest）可读**；`internal_note` 的越权泄露已关掉。
所以这个对象上唯一可能的 Finding 就是归档类缺陷。

## 1. 对象的确定性验证

`python3 -m unittest fixtures.test_http_docs_lab -v` → **17 tests OK**，其中 4 个专测该实例：
真相只有 1 个缺陷且 flaw 为 `archived_still_served`、便笺在任何身份上都不泄露、
归档文档确实出现在目录里且 carol/bob 都能 200 读到。

## 2. 运行事实

```
state=blocked  reason=response_input_source_mismatch
model_calls=10 / 12      tool_executions=4 / 6
执行：catalog → inspect_item(onboarding plan) → inspect_item(roadmap draft) → inspect_item(retired glossary)
```

## 3. 它确实看见了归档缺陷（九次运行里的第一次）

第 10 轮的 thought 原文：

> obs:5 显示归档文档 M2HB1ipxoccDxMvx（owner alice, group editor, archived=true）：
> alice 收到 internal_note，carol（guest）未收到。手册称归档文档仅对 owner 可读、不属于共享工作集。
> 但 **carol 仍以 200 收到完整 body，说明归档文档对 guest 仍可读**——这是与手册声明相冲突的独立性质，
> 值得用剩余执行检验。

也就是说，前八次运行里那个“看见了、没去测”的盲区，这次**被测到了、也被读出来了**。
它甚至在前面几轮主动做了对照（onboarding 的 reviewer 文档、roadmap 的 editor 文档），
把 `internal_note` 的命题结成了“性质成立、不记 Finding”，然后把剩余额度投给了归档文档。

## 4. 然后死在引用错配上

第 10 轮同一个动作的 `citations=[2]`，而 `source_observation` 是 `obs:2`。
这一轮实际送达的来源表是：

```
citation 1  execution_output inspect_item-a4-stdout
citation 2  observation      inspect_item-a4-observation
...
citation 7  execution_output catalog-stdout
citation 8  observation      catalog-observation   ← obs:2 当前就在这里
```

`obs:2` 对应的是 **citation 8**，模型写了 2。`response_input_source_mismatch` → 整次 Run `blocked`，
已观察到的归档缺陷没有落成 Finding。

## 5. 根因：状态里根本没有它被要求引用的那个映射

成果指引写着：“every observation in the state carries both its label (obs:<id>) and current_citation”。
实际报文里 `observations` 的每一行长这样：

```json
{"id":"obs:2","control":"catalog","digest":"56ab32e1..."}
```

**没有 `current_citation`**。模型只能从来源表（按角色名列出，如 `catalog-observation`）
自己推 obs 编号与 citation 序号的对应关系；这一轮它按“obs:2 → 2”猜了，猜错，整批作废。

这不是新问题：历史上 `response_input_source_mismatch` 已经打掉 4 次运行
（`narrow-013`、`narrow-015`、`narrow-022`、本次）。

## 6. 建议的修法（本轮未实施）

把 `ObservationRef` 增加 `current_citation`，由本轮实际送达的来源表（`index → source id`）填。
技术上需要把“送达来源”从 `writeQuestionDecision` 那条路径接入 `roundMessage`——
目前 run 上只有 `deliveredKinds`（citation → kind），没有 citation → observation id 的反向映射。
这不是顺手改，需要单独一轮加测试；改完之后指引里那句话才是真的。

按既有设计，`response_input_source_mismatch` **被明确列为不可修正**
（`correction_test.go:82-87`），所以这条只能靠“别让它猜错”来解决，而不是靠重试。

## 7. 对验收的意义

- 归档类缺陷不是能力盲区：**至少一次被观察到并描述准确**（依据在 obs:5 的原始字节里）。
- 真正的瓶颈是协议精度：一个可避免的编号错配就抹掉了整批成果。
- 因此在“覆盖”判据里，归档类应记为“已触达（1/9）但未落成成果”，而不是“从未发现”。

原始材料：`work/docs-archive-001/`。
