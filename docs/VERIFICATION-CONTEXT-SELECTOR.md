# Context Selector 工程验收与评测准备

> 本文保留付费调用前的工程和预飞结论。160 次正式评测已完成，最终结果见 [正式质量验收](VERIFICATION-CONTEXT-SELECTOR-LIVE.md)。

**工程链路通过，整批语义质量待测。** `llm_semantic_v1` 已通过 Core-B 的独立 `context-selection@1` Profile 在真实 PostgreSQL 上发布固定上下文。新策略由调用方显式采用。旧 G8 和已发布的历史快照保持原协议。当前不建议把 Selector 设为默认策略。

业已保存原始基线 `41dcf6132bad0a6d192f14dfb05735446feba135`。工程首提 `261732e5b68823ca11e1165ab620279c0cdf6829`，容量装配修复 `61c62ba3527ac37db38f4ce508ebe68733253eb8`，均位于独立分支 `dev/context-llm-selector`。云端质量批次在下述批准前状态尚未调用。 [接口契约](core/CONTEXT_SELECTOR.md) · [冻结评测协议](core/CONTEXT_SELECTOR_EVALUATION_PROTOCOL.md)

## 按证据验收

| 项目 | 已核验结果 |
| --- | --- |
| 选材到发布 | 双版次控制中，旧 G8 标记拒选的两条片段通过新选择成组发布。复读后的正文、来源身份、范围、版本与两个摘要均和真实请求一致。 |
| 真实本地模型 | 第一轮 Qwen 回执的空集与 `sufficient` 组合被拒收。第二轮采用独立选材 Profile，在同一道已披露题发布旧版和新版原文以及一条背景片段，Coverage 状态为 `uncertain`。它证明了真实模型可以驱动发布，单题证据不足以判断语义优劣。 |
| 目标容量 | 两条所选原文的后续目标调用与发布时预检的消息摘要和 Token 序列摘要完全相同，目标输入 345 Token。选材自身输入和目标输入分别测量。 |
| 授权和故障 | 17 个确定性工程控制通过，覆盖跨项目、非法句柄、遗漏必要片段、错误材料版本、发布前内容损坏、普通和必要组合超预算、模型拒绝、非法输出、审计回滚、运行中取消、重启 unknown 拒绝重放、关闭后发布阻止、撤权。共享派发测试覆盖超时分类。 |
| 历史兼容和迁移 | 实库组件 5→6 与独立恢复通过。15 张表 99 条历史记录、17 份旧 API 回执逐项一致，旧程序不能接入新写入环境。 |
| 验证命令 | `go vet ./...`、`go test -race -count=1 ./...`、`integration/context_selection.py`、`integration/context_selection_migration.py` 均通过。 |

[真实本地模型与原回执](verification/context-selector/engineering.json) · [包装修复后的 17 项控制](verification/context-selector/engineering-packing-v2.json) · [竞态和单元短测](verification/context-selector/go-race-packing-v2.log) · [实库迁移与独立恢复](CONTEXT_SELECTOR_SCHEMA_MIGRATION.md)

## 零费用预飞

冻结批次中，120 道历史题是回归，40 道新题来自 40 个新文档族。新题含 28 道资料充分题、12 道资料不足题、中英文各 20 道。新金标绑定 49 项事实、51 条精确的 UTF-8 证据范围。旧题事实仍用整份必要源作为保守代理。

第一轮预飞发现 89/120 道历史题的候选包装超出 Selector 自身容量。包装版本 `g8-ranked-passages@2` 使用真实模板预飞容量，并从低排名端将超限的可选片段整条移入未读名单。160/160 道重跑进入确定性回执桥并取得 Token 核对。120 道旧题的 110 个必要来源和 125 项事实依据全部出现在选材器输入中。40 道新题的 51 个必要来源和 49 项事实依据也全部出现在输入中。这里测的是输入可见性。

| 同条件静态组 | 历史必要来源漏选 | 新留出必要来源漏选 | 新留出必要事实漏选 |
| --- | ---: | ---: | ---: |
| 旧 G8 | 59/110 | 23/51 | 22/49 |
| 全量直接提供 | 80/110 | 4/51 | 4/49 |

全量直接提供在历史题中有 28/120 道能整体装入，59 道可答题只有必要片段组能装入，其余 33 道为全量装不下的资料不足题。留出集的正常容量有 38 道能整体装入。两道预注册容量探测题连必要片段组也无法容纳，分别得到 `budget_exceeded`，留在分母。G8 历史原始基准保持原分母，本表使用新统一的目标容量。强语义模型输出、错误宣称充分及最终选择覆盖需要正式实测。

[原始预飞失败](verification/context-selector/preflight-packing-v1.log) · [两轮预飞摘要](verification/context-selector/PREPARATION_SUMMARY.json) · [静态对照逐题数据](verification/context-selector/preflight-score/per-question.json) · [静态对照汇总](verification/context-selector/preflight-score/metrics.json) · [全批封存清单](../integration/fixtures/context_selection_holdout/PROTOCOL_SEAL.json)

## 云端批次与开放边界

0 次云端派发，费用 US$0。已预检 413,116 个含计量预留的输入 Token，单题最高 3,357。每题输出限 700 Token。按官方峰时全未缓存价，已测输入和全额输出的估算上限为 **US$0.2583348**，按冻结输入输出硬上限计最坏 **US$0.309504**。申请单独批准 DeepSeek Flash 最多 160 次，合计不超 **US$0.34**。质量调用通过隔离评测桥，只使用已封存的合成语料。 [官方定价](https://api-docs.deepseek.com/quick_start/pricing/)

首版支持一轮选择和目标首轮容量，补读、自动修订和带历史目标容量未接入。完整生产云 Provider、主 Agent 回答、自然人专业签收和整体 Core-C 质量仍待验。正式结果出来后，预算充足且全量证据能放入的场景应优先比较直接提供。如选材收益只出现在需要取舍或表明缺口的场景，再按该范围启用。
