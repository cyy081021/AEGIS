# Context Selector 独立取舍验收准备

> 本文保留正式调用前的预检结论。实际回执、费用及质量判定见 [独立取舍真实评测](VERIFICATION-CONTEXT-SELECTOR-TRADEOFF-LIVE.md)。

**显式接入与验证准备完成。Selector 新任务族质量尚待实测。** 工程基线为 `dev/context-llm-selector` 的 `27dbbdd134eda13e6e353d7b881c287c41e2fd8f`。本轮完成普通资料独立批次、离线金标、评分、协议、应用路径预检和成本计划。上一批 160 道题的正式结论保持原样。[Provider 工程检查点](VERIFICATION-CONTEXT-SELECTOR-EXPLICIT-PROVIDER.md) · [冻结协议](core/CONTEXT_SELECTOR_TRADEOFF_PROTOCOL.md)

## 已验证

- 40 道新题、236 份合成资料。中英文各 20 题，40 个互不重合的新资料族。30 道主组为必须取舍，另有全量可入窗 4 道、必要材料也超窗 2 道、资料不足 4 道。六道主组提供等价证据。金标及 UTF-8 事实范围只由离线评分读取。
- 40 次本地确定性回执均经过真实 Go 应用、PostgreSQL 和显式 Provider。逐题核对原始请求及响应、合法引用、候选原文、版本范围、转换摘要和目标精确容量。目标首轮的历史和工具 Schema 均为零。38 道已发布预检快照，两个预注册容量探针由应用判为 `budget_exceeded`。这些状态只作工程验证。
- 30 道主组的所有必要规范来源及事实范围均在实际送往 Selector 的消息内。真实 G8 静态选集完整覆盖 20/30，道数分别为英文 11/15 和中文 9/15。全量对照在主组 30/30 超窗；四道全量对照可装入。静态对照没有生成次数。
- 冻结的评分器保留全部 40 个计划分母，区分首次可处理、已发布、依据覆盖、错误充分、完整性与用量。未完成调用、拒绝、响应截断和未知结果保留原状态。尚无新任务族的模型质量分数和独立自然人签收。

| 必须取舍主组 | 样本 | 全量渲染 Token | 最小已标注充分组合 Token | 评测输入上限 |
| --- | ---: | ---: | ---: | ---: |
| 英文 | 15 | 804–880 | 312–340 | 570 |
| 中文 | 15 | 875–926 | 325–343 | 680 |

[40 题逐项容量和对照](verification/context-selector/tradeoff/per-case.json) · [分组汇总](verification/context-selector/tradeoff/summary.json) · [预检日志](verification/context-selector/tradeoff/prepare.log)

## 拟执行批次

本轮 AEGIS 外部生成 **0 次，US$0**。新批次为 DeepSeek Flash、每题一次、40 次硬上限、单次最多 3,648 输入和 700 输出 Token。归档 tokenizer 实测输入合计 88,409 Token，含逐题计量余量的预检计划为 108,889 Token，单次最高 3,234。按预检余量全用且最大输出估算 **US$0.0662667**。锁定每次硬上限后的峰时未缓存费用估算为 **US$0.077376**，所需独立批次授权上限 **US$0.08**。运行器预检同一套出站请求摘要，并要求本机凭据、准确预算参数及持久化发送意图。异常或未知后停止新派发。[请求摘要与计量计划](verification/context-selector/tradeoff/request-plan.json) · [DeepSeek 官方计价](https://api-docs.deepseek.com/quick_start/pricing/)

## 受控反馈与准入

已补齐固定导出检查的两份合成输入和预期观察标签。沿用既有人工批准、固定工具及执行产物引用。该成对夹具与后续模型草稿的联合验收停在准备和接口设计。原 Core-C 综合质量未通过，Core-D 正式准入暂缓。受控切片依据自己的实际证据单独评审，2 小时与 4 小时长稳保留延期。[接口设计与成对夹具](core/CONTROLLED_FEEDBACK_INTERFACE_REVIEW.md)
