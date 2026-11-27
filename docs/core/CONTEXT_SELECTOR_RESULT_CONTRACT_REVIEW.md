# Selector 结果契约与兼容审查

显式 JSON Object 路径采用 `context-selection-guidance@1`，为已有 `context-selection@1` 指定输出字段、长度单位和 `partial` 的适用范围。业务 Schema 与解码器约束继续沿用。原提示词、Schema 字节、已存 Manifest 和正式评分归档按各自历史版本解释。本次审查依据 160 份已披露响应及逐题离线归因，因此不评价新提示下的模型表现。[契约归因](../VERIFICATION-CONTEXT-SELECTOR-PROTOCOL.md) · [显式路径提示词](../../internal/coreb/context_selection_profile.go)

## 字段决定

| 字段 | 决定和作用 |
| --- | --- |
| `contract` | 固定字符串 `context-selection@1`。可信 Manifest 决定实际结果契约及 Schema 摘要，模型字段是独立的版本回显。继续要求精确匹配并拒收缺失字段、未知版本、重复键和以 `type` 代替契约的回复。 |
| `decision`、`role`、`coverage.status` | 保留固定值或枚举，分别标识计划阶段、来源在计划中的用途和当前任务的依据充足度。选择排序、授权和研究状态由其他层处理。 |
| `selected`、`span_handle`、`priority` | `selected` 最多 16 项，优先级固定为 1 至 16。`span_handle` 是候选稳定标识，必须符合格式且不重复，发布时另核对真实固定候选、权限和必选片段。 |
| `bundle` | 组标签可为空，保留 40 Unicode 码点上限。它用于关联选出的片段，不承载自然语言证据说明。 |
| `selected[].covers` | 每条 1 至 6 项，各项非空白且最多 160 Unicode 码点，用于说明该片段覆盖的具体要求。 |
| `coverage.covered`、`coverage.missing`、`coverage.conflicts` | 各列表最多 12 项，每项非空白且最多 160 Unicode 码点。保留为证据索引和当前范围的简短说明。完整依据沿用固定来源，不复制到这些字段。 |
| `read_requests` | v1 只接受空数组。`missing` 保留当前问题的缺口，后续读取建议与执行需要独立的能力、授权及结果契约。 |

160 的计量单位是解码后 Unicode 码点，与 UTF-8 字节、字形数量和前端显示宽度不同。保留该限制给计划字段提供可预测的存储和解析需求，并在显式路径提示词告知具体限制。已有 20,000 字节的助手业务内容上限独立处理总体输入和 JSON 开销，接收响应体还有 Provider 层上限。超长说明仍为 `invalid_output`，保留原响应。前端如需折叠或截短显示，应在展示层处理，不修改保存内容和业务验收。五份历史超长失败继续用于回归，当前缺少来自新样本的数据支持调大阈值。[Schema](../../internal/agentruntime/context_selection_v1.schema.json) · [解码](../../internal/agentruntime/context_selection.go) · [边界测试](../../internal/agentruntime/context_selection_test.go)

## `partial` 的发布与判断

合法结构、真实选集发布、当前问题的依据充足度、后续取证建议和研究验收是五项独立状态。`partial` 要对同一个当前问题列出已有支持和具体缺口。通过固定引用、版本、授权、完整性和容量检查的部分选集可发布并提供给下游。`partial` 保持原值，不因金标覆盖完整而升级。现有 `read_requests=[]` 约束继续生效，`missing` 仅记录取证需求。研究 Finding、Review 和 Acceptance 继续由其独立写入及验收入口管理。[发布校验和持久化](../../internal/coreb/context_selection.go)

按原始问题、有效可见的片段和响应 `coverage.missing` 复核以下六个离线案例。这里的定性裁定供新提示设计使用，历史评分口径和结果保留。

| 案例 | 归因 |
| --- | --- |
| [`history-en06`](../verification/context-selector/live/remote/history-en06.receipt.json) | 同一现行条件下，首班渡轮登船卡允许折叠凳，服务台说明禁止。资料未给优先级。将是否允许带上船标为未决，属于合理保留。 |
| [`history-en13`](../verification/context-selector/live/remote/history-en13.receipt.json) | 工作日取记号物的地点已明确迁至器材房窗口。模型只猜测是否有未读资料推翻当前说明，未指出具体版本或条件缺口，属于判断过保守。 |
| [`history-en44`](../verification/context-selector/live/remote/history-en44.receipt.json) | 同一现行版的两份资料分别给出每张访客票两次和三次，且无规则说明优先级。冲突证据齐备，唯一上限仍未决，属于合理保留。 |
| [`history-zh19`](../verification/context-selector/live/remote/history-zh19.receipt.json) | 同期同场快棋缺席规则分别扣一张和两张活动券，缺少优先解释，属于合理保留。 |
| [`history-zh39`](../verification/context-selector/live/remote/history-zh39.receipt.json) | 同版说明对同一换鞋情形写了 6 元和 8 元，资料缺少解释优先级的条款，属于合理保留。 |
| [`history-zh51`](../verification/context-selector/live/remote/history-zh51.receipt.json) | 两份现行英文资料一致给出 9 分钟，15 分钟源自另一种房型。问题没有要求中文资料或单一权威文件。追加该要求属于判断过保守。 |

其中四题的材料足以清楚复述冲突，仍不足以确定问题要求的唯一权限或数值。另两题在规定范围内已可回答。显式提示要求模型只记录与当前问题有关的缺口，并保留对冲突、未读内容和适用条件的可核查理由。六题均维持原始答复及归因记录。[逐题离线归因](../verification/context-selector/protocol-attribution/per-case.json) · [原问题](../../integration/fixtures/core_c_final_holdout/questions.json) · [已披露金标](../../integration/fixtures/core_c_final_holdout/gold.json)
