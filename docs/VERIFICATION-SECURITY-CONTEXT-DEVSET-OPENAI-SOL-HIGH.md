# GPT-6.2 Sol High 安全开发集同题复测

在 `dev/context-llm-selector` 的 `49f15694653136e66d45440c8a222ad3f47d512f` 基线复测附件 16 题。沿用同一合成语料、固定候选、逐题隔离、应用提示词、快照、业务契约和封存评分器。两组 Selector 实际消息均已比较，去掉独立运行时产生的快照 ID 和候选摘要后，16/16 一致。每组主 Agent 继续使用该组实际发布的选集；两组共同得到正文、来源和顺序完全相同的题只有 2 道。主 Agent 指标反映整个选材和回答链路的变化。

OpenAI Chat Completions 返回 `gpt-6.2-sol`，实际请求使用 `reasoning_effort: "high"`、JSON Object 及 8,192 个含推理的生成 Token 上限。原应用保留 700 Token 的本地输出预留和全部业务字段限制。Flash 基线禁用思考，供应商生成上限为 700 Token。本次改变了模型、推理档位和供应商生成参数。OpenAI 接入限于评测桥，常驻服务及生产默认策略保持原记录。[模型规格](https://developers.openai.com/api/docs/models/gpt-6.2-sol) · [批次配置和实际派发记录](verification/context-selector/security-devset-openai-sol-high/live/run.json)

## 剔除首发无回执后的同题对照

SEC-05 的 Sol 首发无供应商回执，已从两组的配对统计中同时剔除。它的单次重派单独归档。SEC-08 的 Flash 首发有正式回执，应用拒收仍计入交付失败。

| 指标 | DeepSeek Flash | GPT-6.2 Sol High |
| --- | --- | --- |
| Selector 充分性标签符合金标 | 11/15 | 15/15 |
| 完整必要证据实际送达 | 13/14 | 13/14 |
| 必要事实的原文支持实际送达 | 38/42 | 41/42 |
| 主 Agent 答复语义完整（双方都产出答复的 14 题） | 9/14 | 12/14 |

证据组合仍按既有规则将 SEC-16 记为 N/A。回答配对只覆盖两组都产生了主 Agent 答复的 14 题，SEC-08 的交付失败仍保留在上表的证据指标中。下方冻结主批次统计继续保留。

## 主批次对照

| 指标 | DeepSeek Flash | GPT-6.2 Sol High |
| --- | --- | --- |
| 主 Agent 实际派发并通过结构校验 | 15/16 | 15/16 |
| Selector 原始充分性标签符合金标 | 11/16 | 15/16 |
| 完整必要证据组合实际送达 | 14/15 | 13/15 |
| 支持必要事实的原文实际送达 | 42/46 | 41/46 |
| 逐字节核对通过的来源出现次数 | 69 | 42 |
| 主 Agent 答复离线语义复核完整 | 9/15 | 13/15 |
| 主批次已知拒绝或未完成 | SEC-08 业务校验失败 | SEC-05 首次传输结果未知 |
| 工具执行 | 0 | 0 |

来源指标排除无目标版本证据的 SEC-16，仍以冻结分母报告。语义复核覆盖实际答复，采用与 Flash 相同的事后诊断标准，保留原始业务状态及独立人工签收待完成状态。15 份回执通过应用校验不改变答复语义分母。[逐题对照](verification/context-selector/security-devset-openai-sol-high/comparison.json) · [冻结复算](verification/context-selector/security-devset-openai-sol-high/audit/selection-score.json) · [主 Agent 语义复核](verification/context-selector/security-devset-openai-sol-high/agent-answer-review.json)

- **SEC-08。** Sol High 的 Selector 计划正常发布，主 Agent 正确区分 v1 观察和限定条件下的 v2 复测。Flash 的 172 码点拒收仍保留，160 码点业务上限保持原值。
- **SEC-11。** 充分性标签符合金标，但选集漏了正式关联条件 `F06-S01`。答复能说明两条单独记录不足以证明组合路径，遗漏同次运行及固定版本核对。标签正确与完整证据交付分开计分。
- **SEC-16。** Selector 合法发布空选集并给出 `insufficient`。主 Agent 未猜测目标版本结果，但只给了通用不足提示，未写明所缺目标版本、样本和环境的输出记录。
- **SEC-05。** 主批次首发只有 `URLError`，无 HTTP 或供应商回执。离线审计将其记为 `unknown`，并保留应用侧桥接错误产生的 `invalid_output` 原始记录。其余题从新隔离数据库继续，已完成题的原始意图和回执直接沿用。曾有一次本地工作进程导入失败，发生在网络派发前，未计入正式主批次。
- **SEC-05 单次重派。** 经用户明确授权，使用相同模型、推理档位、端点及请求字节重派 1 次。得到 HTTP 200、`finish_reason=stop`，未出现模型拒绝。原始业务输出为 `sufficient`，通过 Go 平台同一解码器，另存完整原始回执。重派只执行 Selector，仍无目标 Agent 实收证据。主批次的首发未知及原分母照旧保留。现有记录无法确认首发中断原因。[补派回执](verification/context-selector/security-devset-openai-sol-high/sec05-retry/receipt.json) · [实际解码器复算](verification/context-selector/security-devset-openai-sol-high/sec05-retry/decoder-replay.json)

## 运行与证据

主批次记录 31 次生成派发意图、30 份可核验用量的回执和 1 次未知。单次补派另有 1 份可核验回执。合计可核验输入 53,562、生成 11,515 Token，生成中含 3,064 个推理 Token。未知请求未计入用量。数据覆盖已披露的开发集；本次未验证真实工具反馈或独立研究复现。

`python -m py_compile`、封存 Flash 归档的完整离线复算、新主批次完整离线复算、SEC-05 补派的 Go 解码器检查及归档 SHA-256 核验均通过。新评分路径验证 OpenAI 请求字段、实际消息、供应商消息与应用账本一致性，并保留原始响应、拒绝和传输未知的独立记录。[复测审计](verification/context-selector/security-devset-openai-sol-high/audit/capture-audit.json) · [证据校验](verification/context-selector/security-devset-openai-sol-high/SHA256SUMS)

Sol High 在本批次的充分性标签和答复语义完整度更高。实际证据交付仍有一题漏选和一题首发未知。原 31/36、Core-C 综合质量和 Core-D 准入结论保持原记录。
