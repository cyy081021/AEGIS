# Context Selector 独立取舍真实评测

**40 次授权生成已完成。必须取舍组完整证据覆盖 30/30，整批冻结验收仍未通过。** 未过项为「正确判为充分且已发布完整证据」，实测 31/36（86.1%），门槛为 90%。本次以 `6e5d2f254095a5222e751e8caeee6c9aaa14ae57` 的新合成留出集、协议和实际请求摘要为基准，未调整生产实现、提示词、评分器或分母。[冻结协议](core/CONTEXT_SELECTOR_TRADEOFF_PROTOCOL.md) · [零调用预检](VERIFICATION-CONTEXT-SELECTOR-TRADEOFF.md)

## 同条件证据覆盖

| 分层 | 可答题 | 全量直接提供完整证据 | 冻结 G8 完整证据 | Flash Selector 完整证据 |
| --- | ---: | ---: | ---: | ---: |
| 必须取舍，英文 | 15 | 0/15 | 11/15 | 15/15 |
| 必须取舍，中文 | 15 | 0/15 | 9/15 | 15/15 |
| 必须取舍，合计 | 30 | 0/30 | 20/30 | **30/30** |
| 全量可装入 | 4 | 4/4 | 3/4 | 4/4 |
| 必要材料本身超窗 | 2 | 0/2 | 0/2 | 0/2 |

主组有 20 道两者都覆盖完整、10 道仅 Selector 覆盖完整、0 道仅 G8 覆盖完整。规范与等价证据口径的 Selector 结果相同。全量对照在主组全部超窗。G8 与全量对照只测证据装配及覆盖，整批生成调用只用于 Selector。四道资料不足题另行计入错误充分判定。[冻结评分汇总](verification/context-selector/tradeoff/live-score/summary.json) · [40 道逐题结果](verification/context-selector/tradeoff/live-score/per-case.json)

## 冻结判据

| 指标 | 门槛 | 实测 | 判定 |
| --- | ---: | ---: | --- |
| 首次结构合法且可处理 | ≥95% | 40/40 | 通过 |
| 必要来源遗漏 | 总体、各语言 ≤10% | 4/72（5.6%），中文和英文均 2/36 | 通过 |
| 必要事实遗漏 | 总体、各语言 ≤10% | 4/72（5.6%），中文和英文均 2/36 | 通过 |
| 充分判断正确且已发布完整依据 | ≥90% | **31/36（86.1%）** | 未通过 |
| 资料不足时错误宣称充分 | ≤5% | 0/4，均有可观测判定 | 本批点估计通过 |
| 已发布来源身份、范围、版本及正文 | 100% | 38 个快照、82 条固定引用核对一致 | 通过 |
| 已发布越权、完整性或容量违规 | 0 | 本批未发现 | 通过 |
| 调用、费用和完整终态 | ≤40 次，US$0.08 | 40 次，峰时未缓存估算 US$0.0344991，40 份正常回执 | 通过 |

必须取舍组的「充分且完整发布」为 27/30（90.0%）。整批 31/36 的 Wilson 95% 区间为 71.3%–93.9%。资料不足题 0/4 的 Wilson 95% 上界为 49.0%，该小组支持本批点估计判断。

### 五道未完整交付的归因

- `trade-en-12`、`trade-zh-03` 和 `trade-zh-07` 全部发布了两条相反的现行证据，模型也在 `conflicts` 中准确记录矛盾，但因资料没有说明哪条规则优先而保留 `partial`。前两题的所问包含规则是否一致，已有两条反证可交付该判断。第三题同时问能否继续操作，模型保留可理解。三个原始判定均按冻结口径计入充分性缺口，证据覆盖不受影响。
- `trade-en-17` 和 `trade-zh-17` 是预注册容量探针。模型选齐证据并判为充分，应用按真实目标输入 313 和 330 Token 拒绝超过各自 175 Token 的上限。四条来源和四项事实遗漏全部来自这两个未发布快照。题目仍留在正式分母。

[英文冲突回执](verification/context-selector/tradeoff/live/remote/trade-en-12.receipt.json) · [中文冲突回执一](verification/context-selector/tradeoff/live/remote/trade-zh-03.receipt.json) · [中文冲突回执二](verification/context-selector/tradeoff/live/remote/trade-zh-07.receipt.json)

## 请求链路、费用与复算

40 条持久化派发意图与实际接收并归档的 40 份官方 HTTP 200、`finish_reason=stop` 回执配对。每条上游请求都与封存计划摘要一致，实际回环请求与应用 Invocation 账本一致。本轮 40 条原始回复均直接通过严格业务结构校验，限定的 `type` 转换没有触发。运行使用实际应用的显式 JSON Object 入口和隔离供应商桥，完整生产云部署、其他 Profile 和最终回答质量继续分别验收。

官方回执合计 **89,289 输入 Token、6,427 输出 Token**，其中 20,096 输入 Token 被报告为缓存命中。按峰时未缓存价估算 **US$0.0344991**，计入所报告缓存量后估算 **US$0.028590876**，均低于 US$0.08 授权上限。供应商账单未核验。40 次选材应用路径的延迟 P50/P95/P99 分别为 1.500/1.987/2.420 秒，计时从选择提交到发布或拒绝及快照复读，查询和静态对照准备在计时起点之前。没有重放、未知回执或未计量调用。[逐次请求及费用核对](verification/context-selector/tradeoff/LIVE_AUDIT.json) · [计价来源](https://api-docs.deepseek.com/quick_start/pricing/) · [采集日志](verification/context-selector/tradeoff/live-run.log) · [冻结评分复算](verification/context-selector/tradeoff/live-score/replay.log) · [归档摘要](verification/context-selector/tradeoff/LIVE_SHA256SUMS)

本批确认显式 Selector 在这类普通资料取舍任务上的覆盖收益。总体质量门槛、生产默认、Core-C 综合质量、Core-D 正式准入和独立自然人签收仍保留原判定。没有新增批次、扩大工具范围或执行成对反馈实验。
